package migrate_test

import (
	"database/sql"
	"io/fs"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/lablup/backend.ai/internal/store/common/migrate"
	"github.com/lablup/backend.ai/migrations"
)

// The ids of the rows that seedBeforePrimaryKeys inserts.
const (
	idSlotType  = "0192a1b2-0000-7000-8000-000000000001"
	idGroup     = "0192a1b2-0000-7000-8000-000000000002"
	idDomain    = "0192a1b2-0000-7000-8000-000000000003"
	idUser      = "0192a1b2-0000-7000-8000-000000000004"
	idProject   = "0192a1b2-0000-7000-8000-000000000005"
	idAgent     = "0192a1b2-0000-7000-8000-000000000006"
	idSession   = "0192a1b2-0000-7000-8000-000000000007"
	idKernel    = "0192a1b2-0000-7000-8000-000000000008"
	idEndpoint  = "0192a1b2-0000-7000-8000-000000000009"
	idRouting   = "0192a1b2-0000-7000-8000-00000000000a"
	idRevisions = "0192a1b2-0000-7000-8000-00000000000b"
)

// seedBeforePrimaryKeys is a database with a user, a project, an agent, a session and a deployment, in
// the schema before the primary key migration: the names are the primary keys of the four tables and users.uuid is the id.
const seedBeforePrimaryKeys = `
INSERT INTO public.resource_slot_types (uuid, slot_name, slot_type) VALUES ('` + idSlotType + `', 'cpu', 'count');
INSERT INTO public.scaling_groups (id, name, driver, driver_opts, scheduler, use_host_network, scheduler_opts, default_deployment_options, default_session_options)
	VALUES ('` + idGroup + `', 'rg1', 'static', '{}', 'fifo', false, '{}', '{}', '{}');
INSERT INTO public.domains (id, name, state) VALUES ('` + idDomain + `', 'd1', 'ready');
INSERT INTO public.user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
	VALUES ('up', 0, 0, 0, 0);
INSERT INTO public.project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ('pp', 0, 0, 0);
INSERT INTO public.users (uuid, username, email, status, domain_name, domain_id, role, resource_policy, sudo_session_enabled)
	VALUES ('` + idUser + `', 'u1', 'u1@example.com', 'active', 'd1', '` + idDomain + `', 'user', 'up', false);
INSERT INTO public.groups (id, name, domain_name, type, resource_policy, total_resource_slots, allowed_vfolder_hosts, dotfiles)
	VALUES ('` + idProject + `', 'p1', 'd1', 'general', 'pp', '{}', '{}', ''::bytea);
INSERT INTO public.agents (uuid, id, status, region, scaling_group, resource_group_id, addr, version, architecture, compute_plugins)
	VALUES ('` + idAgent + `', 'agent-1', 'ALIVE', 'r', 'rg1', '` + idGroup + `', 'tcp://a', '1', 'x86_64', '{}');
INSERT INTO public.agent_resources (agent_id, agent_uuid, slot_name, capacity) VALUES ('agent-1', '` + idAgent + `', 'cpu', 1);
INSERT INTO public.sessions (id, priority, cluster_size, options, resource_group_id, scaling_group_name, domain_name, domain_id, group_id, use_host_network, user_uuid)
	VALUES ('` + idSession + `', 0, 1, '{}', '` + idGroup + `', 'rg1', 'd1', '` + idDomain + `', '` + idProject + `', false, '` + idUser + `');
INSERT INTO public.session_designated_agents (session_id, agent_uuid) VALUES ('` + idSession + `', '` + idAgent + `');
INSERT INTO public.kernels (id, session_id, cluster_size, cluster_role, cluster_idx, local_rank, cluster_hostname, scaling_group, resource_group_id, domain_name, group_id,
		occupied_shares, repl_in_port, repl_out_port, stdin_port, stdout_port, use_host_network, agent, user_uuid)
	VALUES ('` + idKernel + `', '` + idSession + `', 1, 'main', 0, 0, 'main', 'rg1', '` + idGroup + `', 'd1', '` + idProject + `',
		'{}', 1, 2, 3, 4, false, 'agent-1', '` + idUser + `');
INSERT INTO public.endpoints (id, name, created_user, session_owner, domain, project, resource_group, lifecycle_stage, options)
	VALUES ('` + idEndpoint + `', 'e1', '` + idUser + `', '` + idUser + `', 'd1', '` + idProject + `', 'rg1', 'created', '{}');
INSERT INTO public.routings (id, endpoint, session, session_owner, domain, project, status, traffic_ratio, revision)
	VALUES ('` + idRouting + `', '` + idEndpoint + `', '` + idSession + `', '` + idUser + `', 'd1', '` + idProject + `', 'healthy', 1, '` + idRevisions + `');
INSERT INTO public.deployment_designated_agents (endpoint_id, agent_uuid) VALUES ('` + idEndpoint + `', '` + idAgent + `');
`

// finishSeedSessions ends the session and the kernel of the seed: the migrations of the sessions
// need every session finished.
const finishSeedSessions = `
UPDATE public.sessions SET status = 'TERMINATED', terminated_at = now();
UPDATE public.kernels SET status = 'TERMINATED', terminated_at = now();
`

// migrationsBefore returns the embedded migrations whose name sorts before the prefix.
func migrationsBefore(t *testing.T, prefix string) fs.FS {
	t.Helper()
	files := fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".sql") && e.Name() < prefix {
			data, err := fs.ReadFile(migrations.Files, e.Name())
			if err != nil {
				t.Fatal(err)
			}
			files[e.Name()] = &fstest.MapFile{Data: data}
		}
	}
	return files
}

// renamedTables maps the tables the primary key migration renames to their new names.
func renamedTables() map[string]string {
	return map[string]string{
		"groups":                   "projects",
		"scaling_groups":           "resource_groups",
		"endpoints":                "deployments",
		"routings":                 "replicas",
		"prometheus_query_presets": "metric_presets",
	}
}

// renamedColumns maps "table.column" of the schema before the primary key migration to the new column name.
func renamedColumns() map[string]string {
	return map[string]string{
		"agents.id":                "name",
		"agents.uuid":              "id",
		"resource_slot_types.uuid": "id",
		"users.uuid":               "id",
	}
}

// foreignKeys returns every foreign key as `table(columns) -> table(columns) delete update`,
// with the delete and update rule codes, and the deferrable, deferred and validated flags of pg_constraint.
func foreignKeys(t *testing.T, db *sql.DB) []string {
	t.Helper()
	rows, err := db.QueryContext(t.Context(), `
SELECT c.relname, r.relname,
       (SELECT string_agg(a.attname, ',' ORDER BY k.n) FROM unnest(f.conkey) WITH ORDINALITY AS k(num, n)
          JOIN pg_attribute a ON a.attrelid = f.conrelid AND a.attnum = k.num),
       (SELECT string_agg(a.attname, ',' ORDER BY k.n) FROM unnest(f.confkey) WITH ORDINALITY AS k(num, n)
          JOIN pg_attribute a ON a.attrelid = f.confrelid AND a.attnum = k.num),
       f.confdeltype::text, f.confupdtype::text, f.condeferrable::text, f.condeferred::text, f.convalidated::text
FROM pg_constraint f
JOIN pg_class c ON c.oid = f.conrelid
JOIN pg_class r ON r.oid = f.confrelid
JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE f.contype = 'f' AND n.nspname = 'public' AND NOT c.relispartition`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var table, ref, cols, refCols, del, upd, deferrable, deferred, validated string
		if err := rows.Scan(&table, &ref, &cols, &refCols, &del, &upd, &deferrable, &deferred, &validated); err != nil {
			t.Fatal(err)
		}
		out = append(out, strings.Join([]string{table, cols, ref, refCols, del, upd, deferrable, deferred, validated}, " "))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// followRenames rewrites a foreignKeys line of the schema before the primary key migration with the new names.
func followRenames(line string) string {
	parts := strings.Split(line, " ")
	table, cols, ref, refCols := parts[0], parts[1], parts[2], parts[3]
	rename := func(table, cols string) string {
		names := strings.Split(cols, ",")
		for i, c := range names {
			if n, ok := renamedColumns()[table+"."+c]; ok {
				names[i] = n
			}
		}
		return strings.Join(names, ",")
	}
	parts[1], parts[3] = rename(table, cols), rename(ref, refCols)
	if n, ok := renamedTables()[table]; ok {
		parts[0] = n
	}
	if n, ok := renamedTables()[ref]; ok {
		parts[2] = n
	}
	return strings.Join(parts, " ")
}

func TestUUIDPrimaryKeysKeepEveryForeignKey(t *testing.T) {
	db := openEmpty(t)
	ctx := t.Context()
	if err := migrate.UpFS(ctx, db, migrationsBefore(t, "0013")); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, seedBeforePrimaryKeys); err != nil {
		t.Fatal(err)
	}
	before := foreignKeys(t, db)

	if err := migrate.UpFS(ctx, db, migrationsBefore(t, "0014")); err != nil {
		t.Fatal(err)
	}

	want := make([]string, len(before))
	for i, line := range before {
		want[i] = followRenames(line)
	}
	slices.Sort(want)
	got := foreignKeys(t, db)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("foreign keys differ (count %d before, %d after)\nwant: %q\ngot:  %q", len(want), len(got), want, got)
	}
	if len(got) != 154 {
		t.Errorf("%d foreign keys, want 154", len(got))
	}
}

func TestUUIDPrimaryKeysKeepTheRowsPointedAt(t *testing.T) {
	db := openEmpty(t)
	ctx := t.Context()
	if err := migrate.UpFS(ctx, db, migrationsBefore(t, "0013")); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, seedBeforePrimaryKeys); err != nil {
		t.Fatal(err)
	}
	if err := migrate.UpFS(ctx, db, migrationsBefore(t, "0014")); err != nil {
		t.Fatal(err)
	}

	// Each query joins a row to the row it points at by the id and by the name, and must find the one row.
	checks := map[string]string{
		"the ids are the same": `SELECT count(*) FROM public.domains d, public.resource_groups g, public.agents a, public.resource_slot_types s, public.users u
			WHERE d.id = '` + idDomain + `' AND g.id = '` + idGroup + `' AND a.id = '` + idAgent + `' AND s.id = '` + idSlotType + `' AND u.id = '` + idUser + `'`,
		"user to domain":    `SELECT count(*) FROM public.users u JOIN public.domains d ON d.id = u.domain_id AND d.name = u.domain_name WHERE u.id = '` + idUser + `'`,
		"project to domain": `SELECT count(*) FROM public.projects p JOIN public.domains d ON d.name = p.domain_name WHERE p.id = '` + idProject + `' AND d.id = '` + idDomain + `'`,
		"agent to resource group": `SELECT count(*) FROM public.agents a JOIN public.resource_groups g ON g.id = a.resource_group_id AND g.name = a.scaling_group
			WHERE a.id = '` + idAgent + `' AND a.name = 'agent-1'`,
		"agent resource": `SELECT count(*) FROM public.agent_resources r JOIN public.agents a ON a.name = r.agent_id AND a.id = r.agent_uuid
			JOIN public.resource_slot_types s ON s.slot_name = r.slot_name WHERE a.id = '` + idAgent + `' AND s.id = '` + idSlotType + `'`,
		"session": `SELECT count(*) FROM public.sessions s JOIN public.domains d ON d.id = s.domain_id AND d.name = s.domain_name
			JOIN public.resource_groups g ON g.id = s.resource_group_id AND g.name = s.scaling_group_name
			JOIN public.projects p ON p.id = s.group_id JOIN public.users u ON u.id = s.user_uuid WHERE s.id = '` + idSession + `'`,
		"session agent": `SELECT count(*) FROM public.session_designated_agents d JOIN public.agents a ON a.id = d.agent_uuid WHERE d.session_id = '` + idSession + `'`,
		"kernel": `SELECT count(*) FROM public.kernels k JOIN public.agents a ON a.name = k.agent JOIN public.resource_groups g ON g.id = k.resource_group_id AND g.name = k.scaling_group
			JOIN public.domains d ON d.name = k.domain_name WHERE k.id = '` + idKernel + `'`,
		"deployment": `SELECT count(*) FROM public.deployments e JOIN public.domains d ON d.name = e.domain JOIN public.resource_groups g ON g.name = e.resource_group
			WHERE e.id = '` + idEndpoint + `' AND e.project = '` + idProject + `'`,
		"replica": `SELECT count(*) FROM public.replicas r JOIN public.deployments e ON e.id = r.endpoint JOIN public.sessions s ON s.id = r.session
			WHERE r.id = '` + idRouting + `'`,
		"deployment agent": `SELECT count(*) FROM public.deployment_designated_agents d JOIN public.agents a ON a.id = d.agent_uuid WHERE d.endpoint_id = '` + idEndpoint + `'`,
	}
	for name, query := range checks {
		t.Run(name, func(t *testing.T) {
			if n := count(t, db, query); n != 1 {
				t.Fatalf("rows = %d, want 1", n)
			}
		})
	}
}

func TestUUIDPrimaryKeysAreTheIdColumns(t *testing.T) {
	db := openEmpty(t)
	if err := migrate.Up(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"domains", "scaling_groups", "agents", "resource_slot_types", "users"} {
		if table == "scaling_groups" {
			table = "resource_groups"
		}
		var cols string
		err := db.QueryRowContext(t.Context(), `SELECT string_agg(a.attname, ',') FROM pg_index i
			JOIN pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = ANY(i.indkey)
			WHERE i.indrelid = ('public.' || $1)::regclass AND i.indisprimary`, table).Scan(&cols)
		if err != nil {
			t.Fatal(err)
		}
		if cols != "id" {
			t.Errorf("primary key of %s = %q, want id", table, cols)
		}
	}
}

// The name stays unique: a second row of the same name is refused by a unique constraint.
func TestUUIDPrimaryKeysKeepTheNamesUnique(t *testing.T) {
	db := openEmpty(t)
	ctx := t.Context()
	if err := migrate.UpFS(ctx, db, migrationsBefore(t, "0013")); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, seedBeforePrimaryKeys+finishSeedSessions); err != nil {
		t.Fatal(err)
	}
	if err := migrate.Up(ctx, db); err != nil {
		t.Fatal(err)
	}
	cases := map[string]struct{ insert, constraint string }{
		"domain":             {`INSERT INTO public.domains (name, state) VALUES ('d1', 'ready')`, "uq_domains_name"},
		"resource group":     {`INSERT INTO public.resource_groups (name, driver, driver_opts, scheduler, use_host_network, scheduler_opts, default_deployment_options, default_session_options) VALUES ('rg1', 's', '{}', 'f', false, '{}', '{}', '{}')`, "uq_resource_groups_name"},
		"agent":              {`INSERT INTO public.agents (name, region, resource_group_id, addr, version, architecture, compute_plugins) VALUES ('agent-1', 'r', '` + idGroup + `', 'a', '1', 'x', '{}')`, "uq_agents_name"},
		"resource slot type": {`INSERT INTO public.resource_slot_types (slot_name, slot_type) VALUES ('cpu', 'count')`, "uq_resource_slot_types_slot_name"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := db.ExecContext(ctx, c.insert)
			if err == nil || !strings.Contains(err.Error(), c.constraint) {
				t.Fatalf("err = %v, want a violation of %s", err, c.constraint)
			}
		})
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO public.domains (name, state) VALUES ('d2', 'ready')`); err != nil {
		t.Fatalf("a domain of another name: %v", err)
	}
}

const insertRuntimeObject = `INSERT INTO public.runtime_objects (id, external_kind, external_id, target_type, target_id)
	VALUES ('` + idKernel + `', 'pod', 'kernel-1', 'kernel', '` + idSession + `')`

func TestRuntimeObjectsTables(t *testing.T) {
	db := openEmpty(t)
	ctx := t.Context()
	if err := migrate.Up(ctx, db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, insertRuntimeObject); err != nil {
		t.Fatal(err)
	}
	const observe = `INSERT INTO public.runtime_observations (runtime_object_id, target_type, target_id, observed_state, observed_at)
		VALUES ('` + idKernel + `', $1, $2, 'running', now())`

	if _, err := db.ExecContext(ctx, `INSERT INTO public.runtime_objects (external_kind, external_id, target_type, target_id)
		VALUES ('pod', 'kernel-1', 'kernel', '`+idSession+`')`); err == nil || !strings.Contains(err.Error(), "uq_runtime_objects_external") {
		t.Errorf("a second object of the same kind and external id: err = %v", err)
	}
	if _, err := db.ExecContext(ctx, observe, "kernel", idUser); err == nil || !strings.Contains(err.Error(), "fk_runtime_observations_runtime_object") {
		t.Errorf("an observation of another target: err = %v", err)
	}
	if _, err := db.ExecContext(ctx, observe, "kernel", idSession); err != nil {
		t.Fatal(err)
	}
	if n := count(t, db, `SELECT count(*) FROM public.runtime_observations`); n != 1 {
		t.Fatalf("observations = %d, want 1", n)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM public.runtime_objects WHERE id = '`+idKernel+`'`); err != nil {
		t.Fatal(err)
	}
	if n := count(t, db, `SELECT count(*) FROM public.runtime_observations`); n != 0 {
		t.Fatalf("observations after the object is deleted = %d, want 0", n)
	}
}

// alembicShape changes a database built from 0001 to the names a database built by alembic has.
const alembicShape = `
ALTER TABLE public.sessions DROP CONSTRAINT fk_sessions_scaling_group_name_scaling_groups;
ALTER TABLE public.sessions ADD CONSTRAINT fk_sessions_scaling_group_scaling_groups FOREIGN KEY (scaling_group_name) REFERENCES public.scaling_groups(name);
ALTER TABLE public.endpoints ADD COLUMN scaling_group varchar(64) NOT NULL DEFAULT 'default';
ALTER TABLE public.endpoints ADD CONSTRAINT fk_endpoints_scaling_group_scaling_groups FOREIGN KEY (scaling_group) REFERENCES public.scaling_groups(name);
CREATE UNIQUE INDEX ix_endpoints_unique_name_when_not_destroyed ON public.endpoints (name, domain, project);
ALTER TABLE public.prometheus_query_presets DROP CONSTRAINT fk_prometheus_query_presets_category_id_prometheus_quer_8a51;
ALTER TABLE public.prometheus_query_presets ADD CONSTRAINT fk_prometheus_query_presets_category_id FOREIGN KEY (category_id) REFERENCES public.prometheus_query_preset_categories(id) ON DELETE SET NULL;
CREATE INDEX ix_prometheus_query_presets_category_id ON public.prometheus_query_presets (category_id);
CREATE INDEX ix_prometheus_query_presets_metric_name ON public.prometheus_query_presets (metric_name);
CREATE INDEX ix_prometheus_query_presets_name ON public.prometheus_query_presets (name);
ALTER TABLE public.deployment_revisions DROP CONSTRAINT fk_deployment_revisions_endpoint_endpoints;
ALTER TABLE public.deployment_revisions ADD CONSTRAINT deployment_revisions_endpoint_fkey FOREIGN KEY (endpoint) REFERENCES public.endpoints(id) ON DELETE CASCADE;
ALTER TABLE public.endpoint_tokens DROP CONSTRAINT fk_endpoint_tokens_endpoint_endpoints;
ALTER TABLE public.endpoint_tokens ADD CONSTRAINT endpoint_tokens_endpoint_fkey FOREIGN KEY (endpoint) REFERENCES public.endpoints(id) ON DELETE CASCADE;
ALTER TABLE public.entity_shares DROP CONSTRAINT fk_entity_shares_sharer_user_id_users;
ALTER TABLE public.entity_shares ADD CONSTRAINT sharer_user_id FOREIGN KEY (sharer_user_id) REFERENCES public.users(uuid) ON UPDATE CASCADE ON DELETE SET NULL;
ALTER TABLE public.kernels DROP CONSTRAINT fk_kernels_image_id_images;
ALTER TABLE public.kernels ADD CONSTRAINT fk_kernels_image_id FOREIGN KEY (image_id) REFERENCES public.images(id) ON DELETE SET NULL;
ALTER TABLE public.login_sessions DROP CONSTRAINT fk_login_sessions_login_client_type_id_login_client_types;
ALTER TABLE public.login_sessions ADD CONSTRAINT fk_login_sessions_login_client_type_id FOREIGN KEY (login_client_type_id) REFERENCES public.login_client_types(id) ON DELETE SET NULL;
ALTER TABLE public.session_dependencies RENAME CONSTRAINT sess_dep_pk TO pk_session_dependencies;
ALTER TABLE public.storage_namespace RENAME CONSTRAINT pk_storage_namespace TO pk_object_storage_namespace;
ALTER TABLE public.entity_membership_caps DROP CONSTRAINT ck_entity_membership_caps_single_bit;
ALTER TABLE public.entity_membership_caps ADD CONSTRAINT ck_entity_membership_caps_ck_entity_membership_caps_single_bit CHECK (permission > 0 AND (permission::integer & (permission - 1)) = 0);
ALTER TABLE public.entity_membership_caps DROP CONSTRAINT ck_entity_membership_caps_field_scope;
ALTER TABLE public.entity_membership_caps ADD CONSTRAINT ck_entity_membership_caps_ck_entity_membership_caps_field_scope CHECK (all_fields OR permission = ANY (ARRAY[1, 2]));
ALTER TABLE public.entity_membership_fields DROP CONSTRAINT ck_entity_membership_fields_path;
ALTER TABLE public.entity_membership_fields ADD CONSTRAINT ck_entity_membership_fields_ck_entity_membership_fields_path CHECK (path <> '');
ALTER TABLE public.permission_fields DROP CONSTRAINT ck_permission_fields_path;
ALTER TABLE public.permission_fields ADD CONSTRAINT ck_permission_fields_ck_permission_fields_path CHECK (path <> '');
ALTER TABLE public.login_sessions ADD CONSTRAINT uq_login_sessions_session_token UNIQUE (session_token);
ALTER TABLE public.deployment_revision_presets ADD CONSTRAINT fk_deployment_revision_presets_image_id_images FOREIGN KEY (image_id) REFERENCES public.images(id) ON DELETE RESTRICT;
ALTER TABLE public.deployment_revision_presets ADD CONSTRAINT fk_deployment_revision_presets_runtime_variant_runtime_variants FOREIGN KEY (runtime_variant) REFERENCES public.runtime_variants(id) ON DELETE RESTRICT;
ALTER TABLE public.runtime_variant_presets ADD CONSTRAINT fk_runtime_variant_presets_runtime_variant_runtime_variants FOREIGN KEY (runtime_variant) REFERENCES public.runtime_variants(id) ON DELETE CASCADE;
CREATE INDEX ix_images_tag ON public.images (tag);
CREATE UNIQUE INDEX ix_image_name_architecture ON public.images (name, architecture);
CREATE INDEX ix_image_image_tag_registry ON public.images (image, tag, registry);
CREATE UNIQUE INDEX ix_image_alias_unique_ref ON public.image_aliases (image, alias);
CREATE INDEX ix_vfolders_creator_id ON public.vfolders (creator_id);
CREATE INDEX ix_kernels_uuid_prefix ON public.kernels ((CAST(id AS VARCHAR) COLLATE "C"));
CREATE INDEX ix_keypairs_resource_policy ON public.keypairs (resource_policy);
DROP INDEX public.ix_kernels_status_role;
DROP INDEX public.ix_session_templates_type;
DROP INDEX public.ix_session_templates_user_uuid;
DROP INDEX public.ix_sessions_updated_order;
`

// schemaShape returns every column, constraint and index of the public schema, one line each.
func schemaShape(t *testing.T, db *sql.DB) []string {
	t.Helper()
	rows, err := db.QueryContext(t.Context(), `
SELECT 'column ' || table_name || '.' || column_name || ' ' || data_type || ' ' || is_nullable || ' ' || coalesce(column_default, '')
FROM information_schema.columns WHERE table_schema = 'public'
UNION ALL
SELECT 'constraint ' || c.relname || ' ' || k.conname || ' ' || pg_get_constraintdef(k.oid)
FROM pg_constraint k JOIN pg_class c ON c.oid = k.conrelid JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = 'public' AND NOT c.relispartition
UNION ALL
SELECT 'index ' || tablename || ' ' || indexname || ' ' || indexdef FROM pg_indexes WHERE schemaname = 'public'`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		out = append(out, line)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	slices.Sort(out)
	return out
}

// A database with the names alembic gives ends up with the names of a database built from 0001.
func TestAlembicNamesAreAlignedBeforeTheKeysChange(t *testing.T) {
	ctx := t.Context()
	fresh := openEmpty(t)
	if err := migrate.Up(ctx, fresh); err != nil {
		t.Fatal(err)
	}

	db := openEmpty(t)
	if err := migrate.UpFS(ctx, db, migrationsBefore(t, "0012")); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, alembicShape); err != nil {
		t.Fatal(err)
	}
	if err := migrate.Up(ctx, db); err != nil {
		t.Fatal(err)
	}

	got, want := schemaShape(t, db), schemaShape(t, fresh)
	if len(want) < 1000 {
		t.Fatalf("only %d schema lines", len(want))
	}
	if !slices.Equal(got, want) {
		t.Errorf("the schema differs\nonly in the alembic shaped database: %q\nonly in the fresh database: %q",
			difference(got, want), difference(want, got))
	}
}

// difference returns the lines of a that b does not have.
func difference(a, b []string) []string {
	var out []string
	for _, line := range a {
		if _, found := slices.BinarySearch(b, line); !found {
			out = append(out, line)
		}
	}
	return out
}
