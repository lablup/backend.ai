package migrate_test

import (
	"database/sql"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/lablup/backend.ai/internal/domain/rbac"
)

const deploymentGroupsStep = "deployment_groups"

type seedPreset struct {
	Name        string              `yaml:"name"`
	ScopeType   string              `yaml:"scope_type"`
	Permissions map[string][]string `yaml:"permissions"`
}

// seedPresets reads the role presets that `manager seed apply` gives a new database.
func seedPresets(t *testing.T) []seedPreset {
	t.Helper()
	dir := os.DirFS(filepath.Join("..", "..", "..", "..", "seeds", "manager", "role_preset"))
	names, err := fs.Glob(dir, "*.yaml")
	if err != nil || len(names) == 0 {
		t.Fatalf("seed role presets = %v, %v", names, err)
	}
	var out []seedPreset
	for _, name := range names {
		data, err := fs.ReadFile(dir, name)
		if err != nil {
			t.Fatal(err)
		}
		var doc struct {
			Items []seedPreset `yaml:"items"`
		}
		if err := yaml.Unmarshal(data, &doc); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		out = append(out, doc.Items...)
	}
	return out
}

// permissionBits is the sum of the bits of the operations a seed preset names.
func permissionBits(t *testing.T, operations []string) int {
	t.Helper()
	bits := map[string]rbac.Permission{
		"read": rbac.PermissionRead, "update": rbac.PermissionUpdate, "create": rbac.PermissionCreate,
		"soft_delete": rbac.PermissionSoftDelete, "hard_delete": rbac.PermissionHardDelete,
	}
	sum := 0
	for _, op := range operations {
		bit, ok := bits[op]
		if !ok {
			t.Fatalf("unknown operation %q", op)
		}
		sum += int(bit)
	}
	return sum
}

// An installed database takes from the migration the bits of `deployment_group` that the seed
// files give a new database, on the presets and on the roles made from them.
func TestDeploymentGroupBitsOfTheMigrationAreThoseOfTheSeed(t *testing.T) {
	t.Parallel()
	db := openBefore(t, deploymentGroupsStep)
	const domainID = "0192a1b2-0890-7000-8000-0000000000d1"
	mustExec(t, db, `INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('domain', $1)`, domainID)
	var want []string
	for _, preset := range seedPresets(t) {
		scopeType := preset.ScopeType
		if scopeType == "public" {
			scopeType = "global"
		}
		var presetID string
		if err := db.QueryRowContext(t.Context(), `INSERT INTO public.role_presets (name, scope_type, updated_at)
			VALUES ($1, $2, now()) RETURNING id`, preset.Name, scopeType).Scan(&presetID); err != nil {
			t.Fatal(err)
		}
		// The migration reads the preset of a role, not the scope of the role.
		mustExec(t, db, `INSERT INTO public.roles (name, source, scope_type, scope_id, role_preset_id, updated_at)
			VALUES ($1, 'system', 'domain', $2, $3, now())`, preset.Name, domainID, presetID)
		operations, ok := preset.Permissions["deployment_group"]
		if !ok {
			t.Fatalf("the seed preset %s does not name deployment_group", preset.Name)
		}
		// `use` is no operation of a deployment group.
		deploymentOps := slices.DeleteFunc(slices.Clone(preset.Permissions["deployment"]), func(op string) bool { return op == "use" })
		if !slices.Equal(operations, deploymentOps) {
			t.Errorf("%s: deployment_group = %v, want the operations of deployment", preset.Name, operations)
		}
		if bits := permissionBits(t, operations); bits != 0 {
			want = append(want, preset.Name+":"+itoa(bits))
		}
	}
	slices.Sort(want)
	mustUpThrough(t, db, deploymentGroupsStep)
	wantText(t, db, strings.Join(want, ","),
		`SELECT string_agg(name || ':' || bits, ',' ORDER BY name COLLATE "C") FROM (
			SELECT p.name, sum(rp.permission) AS bits FROM public.role_permission_presets rp
			JOIN public.role_presets p ON p.id = rp.role_preset_id WHERE rp.entity_type = 'deployment_group' GROUP BY p.name) AS x`)
	wantText(t, db, strings.Join(want, ","),
		`SELECT string_agg(name || ':' || bits, ',' ORDER BY name COLLATE "C") FROM (
			SELECT r.name, sum(x.permission) AS bits FROM public.permissions x
			JOIN public.roles r ON r.id = x.role_id WHERE x.entity_type = 'deployment_group' GROUP BY r.name) AS y`)
}

// queryID runs an insert that returns the id of its row.
func queryID(t *testing.T, db *sql.DB, query string, args ...any) string {
	t.Helper()
	var id string
	if err := db.QueryRowContext(t.Context(), query, args...).Scan(&id); err != nil {
		t.Fatalf("%v\n%s", err, query)
	}
	return id
}

// execError runs a statement and returns its error.
func execError(t *testing.T, db *sql.DB, query string, args ...any) error {
	t.Helper()
	_, err := db.ExecContext(t.Context(), query, args...)
	return err
}

func TestDeploymentGroupConstraintsAndCascade(t *testing.T) {
	t.Parallel()
	db := openThrough(t, deploymentGroupsStep)
	domain := queryID(t, db, `INSERT INTO public.domains (name, state) VALUES ('d1', 'ready') RETURNING id`)
	mustExec(t, db, `INSERT INTO public.user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ('up', 0, 0, 0, 0)`)
	mustExec(t, db, `INSERT INTO public.project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ('pp', 0, 0, 0)`)
	user := queryID(t, db, `WITH rp AS (INSERT INTO public.resource_policies (name, default_for_unspecified) VALUES ('rp1', 'UNLIMITED') RETURNING id),
		sp AS (INSERT INTO public.storage_policies (name) VALUES ('sp1') RETURNING id)
		INSERT INTO public.users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id, state, desired_state, deleted_at)
		SELECT 'u1', 'u1@example.com', $1, 'user', 'up', false, rp.id, sp.id, 'ready', NULL, NULL FROM rp, sp RETURNING id`, domain)
	project := queryID(t, db, `INSERT INTO public.projects (name, total_resource_slots, allowed_vfolder_hosts, resource_policy, type, domain_id)
		VALUES ('p1', '{}', '{}', 'pp', 'general', $1) RETURNING id`, domain)
	profile := queryID(t, db, `INSERT INTO public.scheduling_profiles (name, scheduler, handler_options) VALUES ('s1', 'fifo', '{}') RETURNING id`)
	resourceGroup := queryID(t, db, `INSERT INTO public.resource_groups (name, scheduling_profile_id) VALUES ('rg1', $1) RETURNING id`, profile)
	deployment := queryID(t, db, `INSERT INTO public.deployments (name, owner_id, project_id, open_to_public, domain_id, resource_group_id, state, state_changed_at, updated_at)
		VALUES ('dep', $1, $2, false, $3, $4, 'ready', now(), now()) RETURNING id`, user, project, domain, resourceGroup)

	const insertGroup = `INSERT INTO public.deployment_groups (project_id, owner_id, name, state) VALUES ($1, $2, $3, 'creating') RETURNING id`
	group := queryID(t, db, insertGroup, project, user, "g1")
	wantError(t, execError(t, db, insertGroup, project, user, "g1"), "uq_deployment_groups_project_id_name")
	other := queryID(t, db, insertGroup, project, user, "g2")

	const insertComponent = `INSERT INTO public.deployment_group_components (deployment_group_id, name, kind, deployment_id, spec, state)
		VALUES ($1, $2, 'deployment', gen_random_uuid(), '{}', 'waiting') RETURNING id`
	llm := queryID(t, db, insertComponent, group, "llm")
	web := queryID(t, db, insertComponent, group, "web-1")
	queryID(t, db, insertComponent, other, "llm")
	wantError(t, execError(t, db, insertComponent, group, "llm"), "uq_deployment_group_components_deployment_group_id_name")
	for _, name := range []string{"Web", "web_1", "web.1", ""} {
		wantError(t, execError(t, db, insertComponent, group, name), "ck_deployment_group_components_name")
	}

	token := queryID(t, db, `INSERT INTO public.deployment_access_tokens (deployment_id, token_hash, deployment_group_id)
		VALUES ($1, decode(repeat('ab', 32), 'hex'), $2) RETURNING id`, deployment, group)
	const insertDependency = `INSERT INTO public.deployment_group_dependencies (component_id, depends_on_component_id, access_token_id)
		VALUES ($1, $2, $3) RETURNING id`
	wantError(t, execError(t, db, insertDependency, web, web, nil), "ck_deployment_group_dependencies_self")
	queryID(t, db, insertDependency, web, llm, token)
	wantError(t, execError(t, db, insertDependency, web, llm, nil), "uq_deployment_group_dependencies_component_id_depends_on")
	wantError(t, execError(t, db, `DELETE FROM public.deployment_group_components WHERE id = $1`, llm),
		"fk_deployment_group_dependencies_depends_on_component_id")

	// The component depended on was inserted first, so the cascade reaches it first.
	mustExec(t, db, `DELETE FROM public.deployment_groups WHERE id = $1`, group)
	wantText(t, db, "1:0:0", `SELECT
		(SELECT count(*) FROM public.deployment_group_components) || ':' ||
		(SELECT count(*) FROM public.deployment_group_dependencies) || ':' ||
		(SELECT count(*) FROM public.deployment_access_tokens)`)
}
