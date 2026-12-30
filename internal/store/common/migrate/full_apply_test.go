package migrate_test

import (
	"database/sql"
	"slices"
	"testing"

	"github.com/lablup/backend.ai/internal/store/common/migrate"
)

// The tests of this file apply every migration, one Up, to a database of main that holds the rows
// of one group of areas. The tests of an area stop at its last migration, so these are the ones
// where a row passes the migrations after it. The rows of the groups share ids and names, so each
// group has its own test. The expected values come from the SQL of the migrations that touch the
// rows, and each check names the file.

// upAll applies every migration to db.
func upAll(t *testing.T, db *sql.DB) {
	t.Helper()
	if err := migrate.Up(t.Context(), db); err != nil {
		t.Fatal(err)
	}
}

// wantCounts compares the number of rows of each query.
func wantCounts(t *testing.T, db *sql.DB, want map[string]int, queries map[string]string) {
	t.Helper()
	for name, query := range queries {
		if n := count(t, db, query); n != want[name] {
			t.Errorf("%s = %d, want %d", name, n, want[name])
		}
	}
}

// rowCounts counts the rows of each query.
func rowCounts(t *testing.T, db *sql.DB, queries map[string]string) map[string]int {
	t.Helper()
	counts := make(map[string]int, len(queries))
	for name, query := range queries {
		counts[name] = count(t, db, query)
	}
	return counts
}

// The rows of the session, storage, registry, artifact and vfolder tables, with the rows of the
// permission graph of the storage and the registry: the roles, the permissions, the presets, the
// labels, the fields and a share.
func TestEveryMigrationAppliesToRowsOfSeveralAreas(t *testing.T) {
	t.Parallel()
	db := dbBefore(t)
	mustExec(t, db, seedMainOthers+volumeRows+storageRows+registryRows+artifactRows)
	// The vfolders of the session seed are on the host `local` and a user's, who has no personal
	// project, and its replica has a status of the session area only. The storage migrations need a
	// host of the volume of volumeRows (`local:vol1`) and the personal project of the user. The
	// replica is finished and has no replica group, so 0051 deletes it.
	const personal1, personal2 = "0192a1b2-0000-7000-8000-0000000007f1", "0192a1b2-0000-7000-8000-0000000007f2"
	mustExec(t, db, `INSERT INTO public.projects (id, name, domain_name, type, resource_policy, total_resource_slots, allowed_vfolder_hosts, dotfiles, creator_id) VALUES
			('`+personal1+`', 'u1', 'd1', 'personal', 'pp', '{}', '{}', ''::bytea, '`+sUser+`'),
			('`+personal2+`', 'u2', 'd1', 'personal', 'pp', '{}', '{}', ''::bytea, '`+sUser2+`');
		INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('project', '`+personal1+`'), ('project', '`+personal2+`');
		UPDATE public.vfolders SET host = 'local:vol1' WHERE host = 'local';
		UPDATE public.vfolders SET "group" = '`+personal1+`' WHERE ownership_type = 'user' AND "user" = '`+sUser+`';
		UPDATE public.vfolders SET "group" = '`+personal2+`' WHERE ownership_type = 'user' AND "user" = '`+sUser2+`';
		UPDATE public.replicas SET status = 'terminated', traffic_status = 'inactive'`)
	stable := insertMainRegistry(t, db, mainRegistry{name: "cr.backend.ai", typ: "harbor2", url: "https://cr.backend.ai", project: ptr("stable")})
	insertMainRegistry(t, db, mainRegistry{name: "cr.backend.ai", typ: "harbor2", url: "https://cr.backend.ai", project: ptr("community")})
	mustExec(t, db, graphRowsOf(sUser, sUser2))
	// A registry in the graph: a domain that owns it, a role of the domain and one of the registry
	// with a permission each, a preset, a label, a field and an accepted share to the domain.
	exec(t, db, `INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('container_registry', $1)`, stable)
	exec(t, db, `INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
		SELECT d.id, r.id, false FROM public.virtual_entities d, public.virtual_entities r
		WHERE d.entity_type = 'domain' AND r.entity_type = 'container_registry'`)
	exec(t, db, `WITH r AS (INSERT INTO public.roles (name, scope_type, scope_id) VALUES ('dom-role', 'domain', $1) RETURNING id)
		INSERT INTO public.permissions (role_id, entity_type, permission) SELECT id, 'container_registry', 1 FROM r`, sDomain)
	exec(t, db, `INSERT INTO public.roles (name, scope_type, scope_id) VALUES ('reg-role', 'container_registry', $1)`, stable)
	exec(t, db, `WITH p AS (INSERT INTO public.role_presets (name, scope_type) VALUES ('reg-preset', 'domain') RETURNING id)
		INSERT INTO public.role_permission_presets (role_preset_id, entity_type, permission) SELECT id, 'container_registry', 1 FROM p`)
	exec(t, db, `INSERT INTO public.entity_labels (entity_type, entity_id, key, value) VALUES ('container_registry', $1, 'k', 'v')`, stable)
	exec(t, db, `INSERT INTO public.entity_fields (entity_type, entity_id, field_type, field_id) VALUES ('container_registry', $1, 'f', 'x')`, stable)
	exec(t, db, `INSERT INTO public.entity_shares (recipient_entity_type, recipient_entity_id, target_entity_type, target_entity_id, permission_cap, status)
		VALUES ('domain', $1, 'container_registry', $2, 1, 'accepted')`, sDomain, stable)
	// A preset row of two bits and one of none: 0043 splits the first and deletes the second.
	exec(t, db, `INSERT INTO public.role_permission_presets (role_preset_id, entity_type, permission) VALUES ('`+idPrst+`', 'vfolder', 3), ('`+idPrst+`', 'agent', 0)`)

	kept := rowCounts(t, db, map[string]string{
		"users": `SELECT count(*) FROM public.users`, "agents": `SELECT count(*) FROM public.agents`,
		"sessions": `SELECT count(*) FROM public.sessions`, "kernels": `SELECT count(*) FROM public.kernels`,
		"vfolders": `SELECT count(*) FROM public.vfolders`, "artifacts": `SELECT count(*) FROM public.artifacts`,
		"artifact registries": `SELECT count(*) FROM public.artifact_registries`,
		"deployments":         `SELECT count(*) FROM public.deployments`,
		"storage volumes":     `SELECT count(*) FROM public.storage_volumes`,
		"agent resources":     `SELECT count(*) FROM public.agent_resources`,
		"keypairs":            `SELECT count(*) FROM public.keypairs`,
	})
	upAll(t, db)
	// 0028 deletes the vfolder of the status delete-complete, the one named trash.
	kept["vfolders"]--

	// The rows that no migration deletes stay: 0015 to 0023 keep the sessions and the kernels,
	// 0024 to 0028 the volumes, the vfolders and the storages, 0029 the registries.
	wantCounts(t, db, kept, map[string]string{
		"users": `SELECT count(*) FROM public.users`, "agents": `SELECT count(*) FROM public.agents`,
		"sessions": `SELECT count(*) FROM public.sessions`, "kernels": `SELECT count(*) FROM public.kernels`,
		"vfolders": `SELECT count(*) FROM public.vfolders`, "artifacts": `SELECT count(*) FROM public.artifacts`,
		"artifact registries": `SELECT count(*) FROM public.artifact_registries`,
		"deployments":         `SELECT count(*) FROM public.deployments`,
		"storage volumes":     `SELECT count(*) FROM public.storage_volumes`,
		"agent resources":     `SELECT count(*) FROM public.agent_resources`,
		"keypairs":            `SELECT count(*) FROM public.keypairs`,
	})
	wantCounts(t, db, map[string]int{
		// 0029 makes a namespace of each registry row, and 0025 a storage of each storage row of both tables.
		"namespaces": 2, "artifact storages": 4,
		// The session area makes a checker of the lifetime of the keypair policies kp1 and kp2 and of the
		// idle timeout of kp1 (the others have none or no limit), and the seed has the utilization one.
		"idle checkers": 4,
		// 0051 deletes the finished replica that has no replica group.
		"replicas": 0,
	}, map[string]string{
		"namespaces":        `SELECT count(*) FROM public.container_registry_namespaces WHERE namespace IN ('stable', 'community')`,
		"artifact storages": `SELECT count(*) FROM public.artifact_storages`,
		"idle checkers":     `SELECT count(*) FROM public.idle_checkers`,
		"replicas":          `SELECT count(*) FROM public.replicas`,
	})
	// 0024: the capabilities of a backend type are a sorted list.
	wantText(t, db, "bare={},vfs={vfolder},zeta={a,b,c}", `SELECT string_agg(name || '=' || capabilities::text, ',' ORDER BY name) FROM public.storage_backend_types`)
	// 0065: a kernel that is terminated counts as released, any other has no release time. The
	// cancelled kernel of the seed is the only one that is not terminated.
	if got := column(t, db, `SELECT id::text || ' ' || state || ' ' || (released_at IS NOT NULL)::text FROM public.kernels ORDER BY id`); !slices.Equal(got, []string{
		sKernel1 + " terminated true", sKernel2 + " terminated true", sKernel3 + " terminated true", sKernel4 + " cancelled false", sKernel5 + " terminated true",
	}) {
		t.Errorf("kernels = %v", got)
	}
	// 0043: the role of a preset row of two bits is two rows of one bit, and a row of no bit goes.
	// 0025 gave the storage types their own type before.
	if got := column(t, db, `SELECT entity_type || ' ' || permission FROM public.role_permission_presets WHERE role_preset_id = $1 ORDER BY entity_type, permission`, idPrst); !slices.Equal(got,
		[]string{"artifact_storage 1", "artifact_storage 2", "vfolder 1", "vfolder 2"}) {
		t.Errorf("preset permissions = %v", got)
	}
	// 0029: the permissions, the labels, the fields and the share of the registry follow its type.
	for _, c := range [][2]string{{"permissions", "entity_type"}, {"role_permission_presets", "entity_type"}, {"entity_labels", "entity_type"}, {"entity_fields", "entity_type"}, {"roles", "scope_type"}} {
		if got := column(t, db, `SELECT DISTINCT `+c[1]+` FROM public.`+c[0]+` WHERE `+c[1]+` LIKE 'container_registry%' ORDER BY 1`); !slices.Equal(got, []string{"container_registry_namespace"}) {
			t.Errorf("%s.%s = %v, want container_registry_namespace", c[0], c[1], got)
		}
	}
	if got := column(t, db, `SELECT target_entity_type || ' ' || status FROM public.entity_shares WHERE recipient_entity_type = 'domain'`); !slices.Equal(got, []string{"container_registry_namespace accepted"}) {
		t.Errorf("share of the registry = %v", got)
	}
	// 0025: a role of the storage scope follows the type of its node.
	if got := text(t, db, `SELECT scope_type FROM public.roles WHERE id = $1`, idRole3); got != "artifact_storage" {
		t.Errorf("role scope type = %s", got)
	}
}

// The rows of the storage tables of main with the registries and the images: the volumes, the
// vfolders with their auto mounts and mount policies, the service links, the storage namespaces
// and their association with a revision, a registry with a credential and the relations to a
// project, the image with an alias and limits, and the membership of a project.
func TestEveryMigrationAppliesToRowsOfTheStorageTables(t *testing.T) {
	t.Parallel()
	db := storageDB(t)
	exec(t, db, vfolderRows+serviceRows+storageRows+registryRows+artifactRows)
	exec(t, db, `INSERT INTO public.vfolder_auto_mounts (id, scope_type, scope_id, vfolder_id, mount_destination, mount_permission) VALUES
		('`+vfAutoGone+`', 'project', '`+stTeam+`', '`+vfGone+`', '/gone', 'rw'),
		('`+vfAuto+`', 'user', '`+stUser1+`', '`+vfUser+`', '/mine', 'wd')`)
	exec(t, db, `INSERT INTO public.vfolder_user_mount_policies (id, vfolder_id, user_id, permission) VALUES
		('`+vfMount+`', '`+vfGone+`', '`+stUser1+`', 'ro'), ('0192a1b2-0500-7000-8000-000000000014', '`+vfUser+`', '`+stUser2+`', 'RO')`)
	exec(t, db, `INSERT INTO public.storage_namespace (id, storage_id, namespace) VALUES ('`+idNS+`', '`+idObj1+`', 'bucket/a')`)
	exec(t, db, `INSERT INTO public.association_artifacts_storages (id, artifact_revision_id, storage_namespace_id, storage_type) VALUES ('`+idAssoc+`', '`+idRevHF+`', '`+idNS+`', 'object_storage')`)
	exec(t, db, `INSERT INTO public.association_groups_users (user_id, group_id) VALUES ('`+stUser1+`', '`+stTeam+`')`)
	server := insertMainRegistry(t, db, mainRegistry{name: "harbor", typ: "harbor2", url: "https://h.example.com", project: ptr("stable"), username: ptr("admin"), password: ptr("pw")})
	other := insertMainRegistry(t, db, mainRegistry{name: "harbor", typ: "harbor2", url: "https://h.example.com", project: ptr("community"), username: ptr("admin"), password: ptr("pw")})
	exec(t, db, `INSERT INTO public.association_container_registries_groups (registry_id, project_id, is_default) VALUES ($1, $2, true), ($3, $2, false)`, server, stTeam, other)
	exec(t, db, `INSERT INTO public.resource_slot_types (slot_name, slot_type) VALUES ('cpu', 'count'), ('mem', 'bytes')`)
	var image string
	if err := db.QueryRowContext(t.Context(), `INSERT INTO public.images (name, image, registry, registry_id, architecture, config_digest, size_bytes, type, labels, resources)
		VALUES ('harbor/img:1', 'img', 'harbor', $1, 'x86_64', repeat('a', 72), 1, 'COMPUTE', '{}', '{"cpu": {"min": "1", "max": "4"}, "mem": {"min": "1g", "max": null}}') RETURNING id::text`, server).Scan(&image); err != nil {
		t.Fatal(err)
	}
	exec(t, db, `INSERT INTO public.image_aliases (alias, image) VALUES ('short', $1)`, image)
	kept := rowCounts(t, db, map[string]string{
		"storage volumes": `SELECT count(*) FROM public.storage_volumes`, "artifact revisions": `SELECT count(*) FROM public.artifact_revisions`,
		"images": `SELECT count(*) FROM public.images`, "vfolders": `SELECT count(*) FROM public.vfolders`,
	})

	upAll(t, db)

	kept["vfolders"]-- // 0028 deletes the vfolder of the status delete-complete.
	wantCounts(t, db, kept, map[string]string{
		"storage volumes": `SELECT count(*) FROM public.storage_volumes`, "artifact revisions": `SELECT count(*) FROM public.artifact_revisions`,
		"images": `SELECT count(*) FROM public.images`, "vfolders": `SELECT count(*) FROM public.vfolders`,
	})
	wantCounts(t, db, map[string]int{
		// 0028 deletes the auto mount and the mount policy of the deleted vfolder with it.
		"auto mounts": 1, "mount policies": 1,
		// 0024 turns the service links into relations of the catalog.
		"backend relations": 1, "volume relations": 1,
		// 0026 renames storage_namespace and 0027 makes the association a column of the revision.
		"storage namespaces": 1,
		// 0029 makes one credential of the two rows of one login and the relations of the project. 0031
		// makes the credentials of the artifact registries and storages, so only those of the registries count.
		"credentials": 1, "credential relations": 1, "project relations": 2, "default project relations": 1,
		"image aliases": 1, "image limits": 2,
		// 0042 drops association_groups_users and only tells the member that is not in the graph.
		"association groups users": 0,
	}, map[string]string{
		"auto mounts":               `SELECT count(*) FROM public.vfolder_auto_mounts`,
		"mount policies":            `SELECT count(*) FROM public.vfolder_user_mount_policies`,
		"backend relations":         `SELECT count(*) FROM public.service_catalog_storage_backend_relations`,
		"volume relations":          `SELECT count(*) FROM public.service_catalog_storage_volume_relations`,
		"storage namespaces":        `SELECT count(*) FROM public.storage_namespaces`,
		"credentials":               `SELECT count(DISTINCT credential_id) FROM public.container_registry_credentials`,
		"credential relations":      `SELECT count(*) FROM public.container_registry_credentials`,
		"project relations":         `SELECT count(*) FROM public.project_container_registry_relations`,
		"default project relations": `SELECT count(*) FROM public.project_container_registry_relations WHERE is_default`,
		"image aliases":             `SELECT count(*) FROM public.image_aliases`,
		"image limits":              `SELECT count(*) FROM public.image_resource_limits`,
		"association groups users":  `SELECT count(*) FROM pg_class WHERE relname = 'association_groups_users'`,
	})
	if got := text(t, db, `SELECT artifact_storage_id || ' ' || namespace FROM public.storage_namespaces WHERE id = $1`, idNS); got != idObj1+" bucket/a" {
		t.Errorf("storage namespace = %s", got)
	}
	if got := text(t, db, `SELECT storage_namespace_id::text FROM public.artifact_revisions WHERE id = $1`, idRevHF); got != idNS {
		t.Errorf("revision namespace = %s, want %s", got, idNS)
	}
	// 0024: the checked time of a link stays, and the holding that was DETECTED is an anomaly.
	if got := text(t, db, `SELECT checked_at::text FROM public.service_catalog_storage_backend_relations`); got != "2026-03-01 00:00:00+00" {
		t.Errorf("backend relation checked_at = %s", got)
	}
	if got := text(t, db, `SELECT anomaly || ' ' || checked_at::text FROM public.service_catalog_storage_volume_relations`); got != "detected 2026-03-02 00:00:00+00" {
		t.Errorf("volume relation = %s", got)
	}
	// 0029: the login of the rows is a basic credential and reaches the namespaces of both.
	if got := text(t, db, `SELECT c.type || ' ' || (c.settings ->> 'username') FROM public.credentials c JOIN public.container_registry_credentials l ON l.credential_id = c.id`); got != "basic admin" {
		t.Errorf("credential = %s", got)
	}
	// 0030: the limits of the image are the numbers of its slots, and the alias keeps its image.
	if got := column(t, db, `SELECT s.slot_name || ':' || l.min::int || ':' || coalesce(l.max::int::text, '-') FROM public.image_resource_limits l
		JOIN public.resource_slot_types s ON s.id = l.resource_slot_type_id WHERE l.image_id = $1 ORDER BY 1`, image); !slices.Equal(got, []string{"cpu:1:4", "mem:1073741824:-"}) {
		t.Errorf("image limits = %v", got)
	}
	if got := text(t, db, `SELECT image_id::text FROM public.image_aliases WHERE alias = 'short'`); got != image {
		t.Errorf("alias image = %s, want %s", got, image)
	}
}

// A database of main with the rows of the policy tables: the three kinds of resource policy, the
// users with their keypairs, the projects, the resource groups, the fair shares and the usage
// buckets, which the migrations of the session area before the policy ones do not touch.
func TestEveryMigrationAppliesToRowsOfThePolicyArea(t *testing.T) {
	t.Parallel()
	db := dbBefore(t)
	mustExec(t, db, seedPolicies+seedGroups+seedFairShares+seedUsage)
	mustExec(t, db, `INSERT INTO public.resource_presets (name, resource_slots, shared_memory, scaling_group_name) VALUES
		('small', '{"cpu": "1", "mem": "1024"}', 64, 'g1'), ('everywhere', '{"cpu": "2"}', NULL, NULL)`)

	upAll(t, db)

	wantCounts(t, db, map[string]int{
		"users": 4, "projects": 3, "resource groups": 2, "presets": 2, "preset slots": 3,
		// 0039 keeps the fair share rows whose domain, group, project and user exist.
		"domain fair shares": 1, "project fair shares": 1, "user fair shares": 1,
	}, map[string]string{
		"users":               `SELECT count(*) FROM public.users`,
		"projects":            `SELECT count(*) FROM public.projects WHERE type = 'general'`,
		"resource groups":     `SELECT count(*) FROM public.resource_groups`,
		"presets":             `SELECT count(*) FROM public.resource_presets`,
		"preset slots":        `SELECT count(*) FROM public.resource_preset_slots`,
		"domain fair shares":  `SELECT count(*) FROM public.domain_fair_shares`,
		"project fair shares": `SELECT count(*) FROM public.project_fair_shares`,
		"user fair shares":    `SELECT count(*) FROM public.user_fair_shares`,
	})
	// 0034: a user takes the policy of its first keypair (is_default, then is_active, then created_at,
	// 0034 line 203) and its user policy.
	for user, policy := range map[string]string{"u1": "kp-default", "u2": "kp2-up2", "u3": "kp2-default", "u4": "kp-default"} {
		wantText(t, db, policy, `SELECT p.name FROM public.users u JOIN public.resource_policies p ON p.id = u.resource_policy_id WHERE u.username = '`+user+`'`)
	}
	// 0036: a resource group gets a scheduling profile; 0038 moves a preset to its group.
	wantText(t, db, "everywhere:NULL,small:g1", `SELECT string_agg(p.name || ':' || COALESCE(g.name, 'NULL'), ',' ORDER BY p.name) FROM public.resource_presets p LEFT JOIN public.resource_groups g ON g.id = p.resource_group_id`)
	wantText(t, db, "2", `SELECT count(*) FROM public.resource_groups WHERE scheduling_profile_id IS NOT NULL`)
	// 0039: the fair share of the domain keeps its weight and takes the ids of the rows it names.
	wantText(t, db, "d1:g1:2.0000:0.500000", `SELECT d.name || ':' || g.name || ':' || f.weight || ':' || f.fair_share_factor FROM public.domain_fair_shares f
		JOIN public.domains d ON d.id = f.domain_id JOIN public.resource_groups g ON g.id = f.resource_group_id`)
	wantText(t, db, "p1:u1:4", `SELECT p.name || ':' || u.username || ':' || f.scheduling_rank FROM public.user_fair_shares f
		JOIN public.projects p ON p.id = f.project_id JOIN public.users u ON u.id = f.user_id`)
	// 0040: the entries of a domain bucket go to domain_usage_bucket_slots with their usage and capacity,
	// and win over the JSON of the bucket (cpu 999).
	wantText(t, db, "cpu:100:8,mem:5:1024", `SELECT string_agg(t.slot_name || ':' || s.resource_usage::int || ':' || s.capacity::int, ',' ORDER BY t.slot_name)
		FROM public.domain_usage_bucket_slots s JOIN public.resource_slot_types t ON t.id = s.resource_slot_type_id WHERE s.usage_bucket_id = '`+pBucket1+`'`)
	// 0040: a slot of a project bucket that has no slot type becomes a slot type that is not enabled.
	wantText(t, db, "false/count/1", `SELECT t.enabled || '/' || t.slot_type || '/' || s.resource_usage::int FROM public.project_usage_bucket_slots s
		JOIN public.resource_slot_types t ON t.id = s.resource_slot_type_id WHERE s.usage_bucket_id = '`+pBucket2+`' AND t.slot_name = 'legacy'`)
}

// fullUserAreaSeed is the rows of the user area tests that do not share an id or a name: the users
// of every status, the roles, the sessions and the history of a login, the records, the settings
// of a notification, an app config and the retention policies.
const fullUserAreaSeed = seedBeforeArea + projectNode + insertUsers + `
INSERT INTO public.projects (id, name, domain_name, type, resource_policy, total_resource_slots, allowed_vfolder_hosts, dotfiles, status, is_active) VALUES
	('0192a1b2-0000-7000-8000-0000000000b2', 'off', 'd1', 'general', 'pp', '{}', '{}', ''::bytea, 'active', false),
	('0192a1b2-0000-7000-8000-0000000000b3', 'gone', 'd1', 'model-store', 'pp', '{}', '{}', ''::bytea, 'deleted', true);
INSERT INTO public.roles (id, name, source, status, scope_type, scope_id) VALUES
	('0192a1b2-0000-7000-8000-0000000000e1', 'live', 'custom', 'active', 'project', '` + uProj + `'),
	('0192a1b2-0000-7000-8000-0000000000e2', 'off', 'custom', 'inactive', 'project', '` + uProj + `'),
	('0192a1b2-0000-7000-8000-0000000000e3', 'gone', 'system', 'deleted', 'project', '` + uProj + `');
INSERT INTO public.user_roles (user_id, role_id) VALUES ('0192a1b2-0000-7000-8000-000000000001', '0192a1b2-0000-7000-8000-0000000000e1');
INSERT INTO public.role_presets (id, name, role_name_template, scope_type) VALUES ('0192a1b2-0000-7000-8000-0000000000c1', 'admin', '{{ scope.name }}-admin', 'project');
INSERT INTO public.role_presets (name, scope_type, deleted_at) VALUES ('old', 'domain', now());
INSERT INTO public.role_presets (name, scope_type) VALUES ('domain_admin', 'domain');
INSERT INTO public.role_permission_presets (role_preset_id, entity_type, permission) VALUES
	('0192a1b2-0000-7000-8000-0000000000c1', 'session', 1),
	('0192a1b2-0000-7000-8000-0000000000c1', 'agent', 3),
	('0192a1b2-0000-7000-8000-0000000000c1', 'vfolder', 0);
INSERT INTO public.roles (id, name, source, status, scope_type, scope_id, role_preset_id)
	VALUES ('0192a1b2-0000-7000-8000-0000000000e4', 'project-admin', 'system', 'active', 'project', '` + uProj + `', '0192a1b2-0000-7000-8000-0000000000c1');
INSERT INTO public.permissions (role_id, entity_type, permission, all_fields) VALUES
	('0192a1b2-0000-7000-8000-0000000000e4', 'session', 1, true),
	('0192a1b2-0000-7000-8000-0000000000e4', 'agent', 1, false);
INSERT INTO public.login_sessions (session_token, user_id, access_key, status) VALUES ('tok', '0192a1b2-0000-7000-8000-000000000001', 'AK', 'active');
INSERT INTO public.login_history (user_id, domain_name, result) VALUES
	('0192a1b2-0000-7000-8000-000000000001', 'd1', 'success'),
	('0192a1b2-0000-7000-8000-000000000001', 'gone', 'failed_blocked'),
	('0192a1b2-0000-7000-8000-000000000001', 'd1', 'failed_rejected_by_hook');
INSERT INTO public.audit_logs (operation, action_name, action_id, description, status, triggered_by) VALUES
	('read', 'a', gen_random_uuid(), 'd', 'success', '0192a1b2-0000-7000-8000-000000000001'),
	('read', 'b', gen_random_uuid(), 'd', 'denied', 'system'),
	('read', 'c', gen_random_uuid(), 'd', 'error', NULL);
INSERT INTO public.error_logs (severity, source, "user", is_read, message, context_lang, context_env, is_cleared) VALUES
	('error', 'manager', '0192a1b2-0000-7000-8000-000000000001', true, NULL, NULL, NULL, NULL),
	(NULL, NULL, NULL, NULL, 'm', 'en', '[]', false);
INSERT INTO public.event_logs (event_domain, event_name, domain_id) VALUES ('d', 'n', 'x');
INSERT INTO public.notification_channels (id, name, channel_type, config, enabled, created_by, created_at, updated_at) VALUES
	('0192a1b2-0000-7000-8000-0000000000f1', 'hook', 'webhook',
	 '{"url": "https://e.example/h", "method": "POST", "content_type": "application/json", "timeout": 5, "success_status_codes": [200, 204], "headers": {"X-Trace": "t", "X-Api-Key": "k"}}',
	 true, '0192a1b2-0000-7000-8000-000000000001', now(), now()),
	('0192a1b2-0000-7000-8000-0000000000f2', 'mail', 'email',
	 '{"smtp": {"host": "smtp.example", "port": 587, "use_tls": true, "timeout": 10},
	   "message": {"from_email": "a@example.com", "to_emails": ["b@example.com"], "subject_template": "s"},
	   "auth": {"username": "u", "password": "p"}}', true, '0192a1b2-0000-7000-8000-0000000000ee', now(), now());
INSERT INTO public.notification_rules (id, name, rule_type, channel_id, message_template, enabled, created_by, created_at, updated_at) VALUES
	('0192a1b2-0000-7000-8000-0000000000a9', 'r1', 'endpoint.lifecycle.changed', '0192a1b2-0000-7000-8000-0000000000f1', 't', true, '0192a1b2-0000-7000-8000-000000000001', now(), now()),
	('0192a1b2-0000-7000-8000-0000000000aa', 'r2', 'session.started', '0192a1b2-0000-7000-8000-0000000000f9', 't', true, '0192a1b2-0000-7000-8000-000000000001', now(), now());
INSERT INTO public.app_config_definitions (config_name) VALUES ('theme'), ('limits');
INSERT INTO public.app_config_allow_list (config_name, scope_type, rank) VALUES ('theme', 'public', 0), ('theme', 'domain', 1);
INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('domain', '` + uDomain + `');
INSERT INTO public.app_config_fragments (config_name, scope_type, scope_id, config) VALUES
	('theme', 'domain', '` + uDomain + `', '{"color": "red"}'),
	('theme', 'domain', '0192a1b2-0000-7000-8000-0000000000ff', '{"color": "blue"}');
INSERT INTO public.retention_policies (category, retention_period, enabled) VALUES ('reconcile_history', interval '30 days', true), ('logs', interval '7 days', false);
`

// The users, the roles, the login history and the records of main pass every migration. A login
// history row of failed_rejected_by_hook is the one 0069 converts.
func TestEveryMigrationAppliesToRowsOfTheUserArea(t *testing.T) {
	t.Parallel()
	db := dbBefore(t)
	mustExec(t, db, fullUserAreaSeed)

	upAll(t, db)

	wantCounts(t, db, map[string]int{
		"users": 6, "projects": 2, "roles": 4, "role user relations": 2, "login sessions": 0, "login history": 3,
		"audit logs": 3, "error logs": 2, "notification channels": 2, "notification rules": 1,
		"app config definitions": 6, "app config fragments": 1, "retention policies": 3,
	}, map[string]string{
		"users":                  `SELECT count(*) FROM public.users`,
		"projects":               `SELECT count(*) FROM public.projects WHERE name IN ('off', 'gone')`,
		"roles":                  `SELECT count(*) FROM public.roles WHERE name IN ('live', 'off', 'gone', 'project-admin')`,
		"role user relations":    `SELECT count(*) FROM public.role_user_relations`,
		"login sessions":         `SELECT count(*) FROM public.login_sessions`,
		"login history":          `SELECT count(*) FROM public.login_history`,
		"audit logs":             `SELECT count(*) FROM public.audit_logs`,
		"error logs":             `SELECT count(*) FROM public.error_logs`,
		"notification channels":  `SELECT count(*) FROM public.notification_channels`,
		"notification rules":     `SELECT count(*) FROM public.notification_rules`,
		"app config definitions": `SELECT count(*) FROM public.app_config_definitions`,
		"app config fragments":   `SELECT count(*) FROM public.app_config_fragments`,
		"retention policies":     `SELECT count(*) FROM public.retention_policies`,
	})
	// 0079: the domain of the admin user gets a role of the preset domain_admin, named by the
	// preset and the domain, with its graph node.
	wantText(t, db, "domain_admin-"+uDomain[:8]+"|system|ready|domain|"+uDomain+"|true",
		`SELECT r.name || '|' || r.source || '|' || r.state || '|' || r.scope_type || '|' || r.scope_id || '|' ||
			(r.role_preset_id = (SELECT id FROM public.role_presets WHERE name = 'domain_admin'))::text
		 FROM public.roles r WHERE r.role_preset_id = (SELECT id FROM public.role_presets WHERE name = 'domain_admin')`)
	wantText(t, db, "1", `SELECT count(*)::text FROM public.virtual_entities v JOIN public.roles r ON r.id = v.entity_id
		WHERE v.entity_type = 'role' AND r.name = 'domain_admin-`+uDomain[:8]+`'`)
	// 0073: the three definitions of the WebUI come after the two of main.
	// 0093: publicConfig.
	wantText(t, db, "domainConfig,limits,publicConfig,publicConfigByDomain,theme,userConfig", `SELECT string_agg(name, ',' ORDER BY name) FROM public.app_config_definitions`)
	// 0042: the status becomes the state and the flags.
	wantText(t, db, "ready/true/true,ready/false/true,ready/true/false,deleted/true/true,purging/true/true,purging/true/true",
		`SELECT string_agg(state || '/' || is_active || '/' || email_verified, ',' ORDER BY username = 'active' DESC, id) FROM public.users`)
	// 0043: a role has a state, and a role that was not active is deleted.
	for name, want := range map[string]string{"live": "ready/false", "off": "deleted/true", "gone": "deleted/true"} {
		if got := textOf(t, db, `SELECT state || '/' || (deleted_at IS NOT NULL) FROM public.roles WHERE name = $1`, name); got != want {
			t.Errorf("role %s = %q, want %q", name, got, want)
		}
	}
	// 0043: the READ of the session and the agent comes with the READ of the metric types, which 0087 deletes.
	wantText(t, db, "agent:1,agent:2,session:1",
		`SELECT string_agg(entity_type || ':' || permission, ',' ORDER BY entity_type, permission) FROM public.role_permission_presets WHERE role_preset_id = '0192a1b2-0000-7000-8000-0000000000c1'`)
	// 0044: the login of an existing domain takes its id and one of a domain that is gone keeps none.
	wantText(t, db, uDomain, `SELECT domain_id::text FROM public.login_history WHERE result = 'success'`)
	wantText(t, db, "", `SELECT domain_id::text FROM public.login_history WHERE result = 'failed_blocked'`)
	// 0069: failed_rejected_by_hook is failed_rejected_by_policy, the others stay.
	wantText(t, db, "failed_blocked,failed_rejected_by_policy,success", `SELECT string_agg(result, ',' ORDER BY result) FROM public.login_history`)
	// 0045: a fragment of a scope that is gone is deleted.
	wantText(t, db, "red", `SELECT settings ->> 'color' FROM public.app_config_fragments`)
	// 0046: the notification config of a channel splits into settings and secret, the rule of a
	// channel that is gone is deleted and the creator that is no user is cleared.
	wantText(t, db, "true", `SELECT (settings = '{"url": "https://e.example/h", "headers": {"X-Trace": "t"}, "timeout_seconds": 5, "content_type": "application/json", "success_status_codes": [200, 204]}'::jsonb)::text
		FROM public.notification_channels WHERE name = 'hook'`)
	wantText(t, db, "true", `SELECT (secret::jsonb = '{"headers": {"X-Api-Key": "k"}}'::jsonb)::text FROM public.notification_channels WHERE name = 'hook'`)
	wantText(t, db, "", `SELECT created_by::text FROM public.notification_channels WHERE name = 'mail'`)
	wantText(t, db, "error,error", `SELECT string_agg(severity, ',') FROM public.error_logs`)
	wantText(t, db, "", `SELECT to_regclass('public.event_logs')::text`)
	wantText(t, db, "logs,runtime_observations,transition_history", `SELECT string_agg(category, ',' ORDER BY category) FROM public.retention_policies`)
}

// The rows of the deployment tests pass every migration: the runtime variants and their presets,
// the metric presets, the model cards, the deployments with their revisions, replicas and routes.
func TestEveryMigrationAppliesToRowsOfTheDeploymentArea(t *testing.T) {
	t.Parallel()
	db := dbBefore(t)
	mustExec(t, db, withIDs(deploymentSeed))
	// main puts every deployment, project and user in the permission graph: 0111 requires the
	// node of a model deployment, and 0134 those of the project and the user of an ingress.
	mustExec(t, db, `INSERT INTO public.virtual_entities (entity_type, entity_id) SELECT 'deployment', id FROM public.deployments
		UNION ALL SELECT 'project', id FROM public.projects
		UNION ALL SELECT 'user', id FROM public.users`)

	upAll(t, db)

	wantCounts(t, db, map[string]int{
		// 0051 deletes the destroyed deployment whose owner is no user (e8) and keeps the other seven.
		"deployments": 7, "ghost deployments": 0,
		// The revision of the deleted deployment goes with it (0051).
		"deployment revisions": 3,
		"replica groups":       4,
		// 0051 deletes the finished replica that has no replica group (rf).
		"replicas": 8,
		// 0051 moves the KERNEL rules of cpu_util, mem and cuda_util and the prometheus rule with a
		// preset, and deletes the others after it tells them.
		"deployment auto scaling rules": 4,
		"agent deployment relations":    1,
		"runtime variant presets":       2,
		"sessions":                      4,
		"model cards":                   1, "runtime variants": 1, "deployment revision presets": 1,
		// 0047 adds three presets of the deployment utilization.
		"metric presets": 10,
	}, map[string]string{
		"deployments":                   `SELECT count(*) FROM public.deployments`,
		"ghost deployments":             `SELECT count(*) FROM public.deployments WHERE name = 'ghost-owner'`,
		"deployment revisions":          `SELECT count(*) FROM public.deployment_revisions`,
		"replica groups":                `SELECT count(*) FROM public.replica_groups`,
		"replicas":                      `SELECT count(*) FROM public.replicas`,
		"deployment auto scaling rules": `SELECT count(*) FROM public.deployment_auto_scaling_rules`,
		"agent deployment relations":    `SELECT count(*) FROM public.agent_deployment_relations`,
		"runtime variant presets":       `SELECT count(*) FROM public.runtime_variant_presets`,
		"sessions":                      `SELECT count(*) FROM public.sessions`,
		"model cards":                   `SELECT count(*) FROM public.model_cards`,
		"runtime variants":              `SELECT count(*) FROM public.runtime_variants`,
		"deployment revision presets":   `SELECT count(*) FROM public.deployment_revision_presets`,
		"metric presets":                `SELECT count(*) FROM public.metric_presets`,
	})
	// 0051: the lifecycle_stage of a deployment is its state and its desired state.
	expectRows(t, db, `SELECT name, state, desired_state, terminated_at IS NOT NULL FROM public.deployments ORDER BY created_at`, [][]string{
		{"ready", "ready", "ready", "false"},
		{"rollback", "rolling_back", "ready", "false"},
		{"destroyed-running", "terminating", "terminated", "false"},
		{"destroyed-clean", "terminated", "terminated", "true"},
		{"destroying", "terminating", "terminated", "false"},
		{"pending", "pending", "ready", "false"},
		{"created", "ready", "ready", "false"},
	})
	// 0051: the status and the traffic status of a replica are its state and its traffic.
	expectRows(t, db, `SELECT id::text, state, traffic, replica_group_id::text FROM public.replicas ORDER BY id`, [][]string{
		{deploymentIDs()["ra"], "running", "active", deploymentIDs()["g1"]},
		{deploymentIDs()["rb"], "running", "inactive", deploymentIDs()["g1"]},
		{deploymentIDs()["rc"], "creating", "inactive", deploymentIDs()["g1"]},
		{deploymentIDs()["rd"], "terminated", "inactive", deploymentIDs()["g1"]},
		{deploymentIDs()["re"], "terminated", "inactive", deploymentIDs()["g1"]},
		{deploymentIDs()["rg-"], "running", "inactive", deploymentIDs()["g1"]},
		{deploymentIDs()["rh"], "running", "active", deploymentIDs()["g1"]},
		{deploymentIDs()["ru1"], "terminating", "inactive", deploymentIDs()["g1"]},
	})
	expectRows(t, db, `SELECT id::text, state FROM public.replica_groups ORDER BY id`, [][]string{
		{deploymentIDs()["g1"], "ready"}, {deploymentIDs()["g2"], "terminating"}, {deploymentIDs()["g3"], "deploying"}, {deploymentIDs()["g4"], "terminating"},
	})
}
