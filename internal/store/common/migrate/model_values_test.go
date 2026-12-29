package migrate_test

import (
	"database/sql"
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/migrations"
)

const modelValuesStep = "migrate_model_values"

// modelValuesSeed adds to deploymentSeed revisions of main that keep a complete model definition
// or name no model folder, and a revision of a destroyed deployment.
const modelValuesSeed = `
UPDATE public.deployment_revisions SET model_definition = '{"models":[{"name":"m","service":{"port":8000}}]}',
	model_definition_path = 'model.yaml', vfolder_subpath = 'weights', environ = '{"A":"1"}', created_at = '2026-01-01'
	WHERE id = '{r1}';
INSERT INTO public.deployment_revisions (id, endpoint, revision_number, resource_group, resource_opts, cluster_mode, runtime_variant_id, model_definition, created_at) VALUES
	('0192b000-0000-7000-8000-0000000000e1', '{e1}', 2, 'rg1', '{"shmem":"1g"}', 'SINGLE_NODE', '{rv}', '{"models":[]}', '2026-01-02'),
	('0192b000-0000-7000-8000-0000000000e2', '{e1}', 3, 'rg1', '{}', 'SINGLE_NODE', '{rv}', NULL, '2026-01-03'),
	('0192b000-0000-7000-8000-0000000000e3', '{e3}', 1, 'rg1', '{}', 'SINGLE_NODE', '{rv}', 'null', '2026-01-03');
`

// modelValuesRows are rows in the shape before the migration, with fixed ids: the graph of the
// deployments as main has it, shares of each status, and deployments that are not to migrate or
// name only a part of the model columns.
const modelValuesRows = `
-- e5 names a model folder only, e6 names no model, e7 is a model deployment already.
INSERT INTO public.deployment_revisions (id, deployment_id, revision_number, model_vfolder_id, model_definition, model_definition_override, runtime_variant_id, created_at) VALUES
	('0192b000-0000-7000-8000-0000000000e5', '{e5}', 1, '{vf}', NULL, NULL, NULL, '2026-01-05'),
	('0192b000-0000-7000-8000-0000000000e6', '{e6}', 1, NULL, NULL, '{"models":[]}', NULL, '2026-01-06'),
	('0192b000-0000-7000-8000-0000000000e7', '{e7}', 2, '{vf}', NULL, NULL, '{rv}', '2026-01-07');
UPDATE public.deployment_revisions SET model_definition = '{"models":[]}', model_definition_override = '{"models":[{"name":"o"}]}' WHERE id = '{r2}';
INSERT INTO public.model_deployments (id, created_at) VALUES ('{e7}', '2026-01-07');
-- Model revisions that are not a complete definition of main: one made new, whose deployment
-- revision has no definition, and one that holds another definition than its deployment revision.
INSERT INTO public.deployment_revisions (id, deployment_id, revision_number, model_definition, created_at) VALUES
	('0192b000-0000-7000-8000-0000000000e8', '{e7}', 3, '{"models":[]}', '2026-01-07');
INSERT INTO public.model_revisions (id, model_deployment_id, revision_number, deployment_revision_id, model_definition_override, created_at) VALUES
	('0192b000-0000-7000-8000-0000000000b2', '{e7}', 2, '0192b000-0000-7000-8000-0000000000e7', '{"models":[{"name":"new"}]}', '2026-01-07'),
	('0192b000-0000-7000-8000-0000000000b3', '{e7}', 3, '0192b000-0000-7000-8000-0000000000e8', '{"models":[{"name":"other"}]}', '2026-01-07');
UPDATE public.deployments SET managed_by = 'model_deployment' WHERE id = '{e7}';

INSERT INTO public.virtual_entities (entity_type, entity_id) SELECT t, i::uuid FROM (VALUES
	('project', '{project}'), ('user', '{user}'), ('user', '{ghost}'), ('project', '{missing}'),
	('deployment', '{e1}'), ('deployment', '{e2}'), ('deployment', '{e3}'), ('deployment', '{e4}'),
	('deployment', '{e5}'), ('deployment', '{e6}'), ('deployment', '{e7}'), ('model_deployment', '{e7}'),
	('entity_share', '0192b000-0000-7000-8000-0000000000f1'), ('entity_share', '0192b000-0000-7000-8000-0000000000f2'),
	('entity_share', '0192b000-0000-7000-8000-0000000000f3'), ('entity_share', '0192b000-0000-7000-8000-0000000000f4')
) AS x (t, i) ON CONFLICT DO NOTHING;
INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT v.id, v.id, false FROM public.virtual_entities v ON CONFLICT DO NOTHING;
INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id)
SELECT v.id, v.id FROM public.virtual_entities v ON CONFLICT DO NOTHING;
-- The project and the owner own and govern each deployment; a deployment owns and governs its shares.
INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT s.id, d.id, false FROM public.virtual_entities s, public.virtual_entities d
WHERE d.entity_type = 'deployment' AND s.entity_id IN ('{project}', '{user}') ON CONFLICT DO NOTHING;
INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id)
SELECT d.id, s.id FROM public.virtual_entities s, public.virtual_entities d
WHERE d.entity_type = 'deployment' AND s.entity_id IN ('{project}', '{user}') ON CONFLICT DO NOTHING;
INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT d.id, s.id, false FROM public.virtual_entities d, public.virtual_entities s
WHERE d.entity_type = 'deployment' AND d.entity_id = '{e1}' AND s.entity_type = 'entity_share' ON CONFLICT DO NOTHING;
INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id)
SELECT s.id, d.id FROM public.virtual_entities d, public.virtual_entities s
WHERE d.entity_type = 'deployment' AND d.entity_id = '{e1}' AND s.entity_type = 'entity_share' ON CONFLICT DO NOTHING;
INSERT INTO public.entity_shares (id, recipient_entity_type, recipient_entity_id, target_entity_type, target_entity_id, permission_cap, status, created_at, updated_at) VALUES
	('0192b000-0000-7000-8000-0000000000f1', 'user', '{ghost}', 'deployment', '{e1}', 4, 'accepted', '2026-01-01', '2026-01-01'),
	('0192b000-0000-7000-8000-0000000000f2', 'project', '{missing}', 'deployment', '{e1}', 4, 'pending', '2026-01-01', '2026-01-01'),
	('0192b000-0000-7000-8000-0000000000f3', 'user', '{ghost}', 'deployment', '{e1}', 4, 'rejected', '2026-01-01', '2026-01-01'),
	('0192b000-0000-7000-8000-0000000000f4', 'user', '{ghost}', 'deployment', '{e1}', 4, 'revoked', '2026-01-01', '2026-01-01');
-- A value in each column the migration copies that the rows above leave empty or at its default.
INSERT INTO public.device_models (id, display_name, memory) VALUES ('0192b000-0000-7000-8000-0000000000c1', 'gpu', 1024);
INSERT INTO public.recipes (id, name, kind, scope_type) VALUES ('0192b000-0000-7000-8000-0000000000c2', 'recipe', 'model_deployment', 'public');
INSERT INTO public.recipe_revisions (id, recipe_id, number) VALUES ('0192b000-0000-7000-8000-0000000000c3', '0192b000-0000-7000-8000-0000000000c2', 1);
INSERT INTO public.recipe_configurations (id, revision_id, name, rank, device_condition)
	VALUES ('0192b000-0000-7000-8000-0000000000c4', '0192b000-0000-7000-8000-0000000000c3', 'cpu', 1, 'cpu');
UPDATE public.deployment_revisions SET cuda_devices = 2, device_model_id = '0192b000-0000-7000-8000-0000000000c1',
	recipe_revision_id = '0192b000-0000-7000-8000-0000000000c3', recipe_configuration_id = '0192b000-0000-7000-8000-0000000000c4',
	recipe_changed_fields = '{environ}' WHERE id = '{r1}';
INSERT INTO public.auth_providers (id, slug, kind, name) VALUES ('0192b000-0000-7000-8000-0000000000c5', 'idp', 'oidc', 'idp');
UPDATE public.entity_memberships m SET source_auth_provider_id = '0192b000-0000-7000-8000-0000000000c5'
	FROM public.virtual_entities s, public.virtual_entities d
	WHERE m.virtual_entity_id = s.id AND m.member_entity_id = d.id AND s.entity_id = '{project}' AND d.entity_id = '{e1}';
UPDATE public.scope_bindings b SET permission_cap = 4
	FROM public.virtual_entities s, public.virtual_entities d
	WHERE b.scope_entity_id = s.id AND b.virtual_entity_id = d.id AND s.entity_id = '{project}' AND d.entity_id = '{e1}';
-- The accepted share lends e1 with a field limit.
INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT s.id, d.id, true FROM public.virtual_entities s, public.virtual_entities d
WHERE s.entity_id = '{ghost}' AND d.entity_type = 'deployment' AND d.entity_id = '{e1}';
INSERT INTO public.entity_membership_caps (membership_id, permission, all_fields)
SELECT id, 1, false FROM public.entity_memberships WHERE capped;
INSERT INTO public.entity_membership_fields (cap_id, path) SELECT id, 'name' FROM public.entity_membership_caps;
`

// modelValuesDB is a database with the seed and the rows, before the migration. since is the time
// of the database before the rows.
type modelValuesDB struct {
	pool  *pgxpool.Pool
	db    *sql.DB
	since time.Time
}

func openModelValues(t *testing.T) modelValuesDB {
	t.Helper()
	before := migrationFiles(t, modelValuesStep, false)
	pool := dbtest.NewSeeded(t, migrationFiles(t, "unfinished_sessions", false), withIDs(deploymentSeed+modelValuesSeed), before)
	db := stdlib.OpenDBFromPool(pool)
	t.Cleanup(func() { _ = db.Close() })
	since := databaseNow(t, db)
	mustExec(t, db, withIDs(modelValuesRows))
	return modelValuesDB{pool: pool, db: db, since: since}
}

// addResolvedColumn adds the column of the migration alone, for a test that moves the values itself.
func addResolvedColumn(t *testing.T, db *sql.DB) {
	t.Helper()
	mustExec(t, db, `ALTER TABLE public.model_revisions ADD COLUMN model_definition_resolved boolean DEFAULT false NOT NULL`)
}

// runModelValuesBlock runs the data statements of the migration and returns their notices.
func runModelValuesBlock(t *testing.T, pool *pgxpool.Pool) []string {
	t.Helper()
	names, err := fs.Glob(migrations.Files, "*_"+modelValuesStep+".sql")
	if err != nil || len(names) != 1 {
		t.Fatalf("migration %s: %v, %v", modelValuesStep, names, err)
	}
	file, err := fs.ReadFile(migrations.Files, names[0])
	if err != nil {
		t.Fatal(err)
	}
	_, block, _ := strings.Cut(string(file), "-- +goose StatementBegin")
	block, _, _ = strings.Cut(block, "-- +goose StatementEnd")
	var notices []string
	cfg := pool.Config().ConnConfig.Copy()
	cfg.OnNotice = func(_ *pgconn.PgConn, n *pgconn.Notice) { notices = append(notices, n.Message) }
	conn, err := pgx.ConnectConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(t.Context()) }()
	if _, err := conn.Exec(t.Context(), block); err != nil {
		t.Fatal(err)
	}
	return notices
}

// dumpRows is every row of every table, sorted. A generated id is replaced by what its row links,
// and a time after since by "now", so two databases that hold the same rows give the same text.
func dumpRows(t *testing.T, db *sql.DB, since time.Time) []string {
	t.Helper()
	var pairs []string
	for _, r := range queryRows(t, db, `
		WITH node AS (SELECT id, 'node(' || entity_type || ':' || entity_id || ')' AS k FROM public.virtual_entities),
		member AS (SELECT m.id, 'member(' || s.k || '>' || e.k || ')' AS k FROM public.entity_memberships m
			JOIN node s ON s.id = m.virtual_entity_id JOIN node e ON e.id = m.member_entity_id),
		cap AS (SELECT c.id, 'cap(' || m.k || ':' || c.permission || ')' AS k FROM public.entity_membership_caps c JOIN member m ON m.id = c.membership_id)
		SELECT id::text, k FROM node UNION ALL SELECT id::text, k FROM member UNION ALL SELECT id::text, k FROM cap
		UNION ALL SELECT id::text, 'modelrev(' || deployment_revision_id || ')' FROM public.model_revisions
		UNION ALL SELECT id::text, 'mount(' || deployment_revision_id || ':' || vfolder_id || ')' FROM public.deployment_revision_mounts
		UNION ALL SELECT id::text, 'presetvalue(' || deployment_revision_id || ':' || key || ':' || value || ')'
			FROM public.deployment_revision_runtime_variant_preset_values`) {
		pairs = append(pairs, r[0], r[1])
	}
	ids := strings.NewReplacer(pairs...)
	stamp := regexp.MustCompile(`"(\w+_at)": "([^"]+)"`)
	var out []string
	for _, table := range queryRows(t, db, `SELECT tablename FROM pg_tables WHERE schemaname = 'public' AND tablename <> 'goose_db_version'`) {
		name := pgx.Identifier{table[0]}.Sanitize()
		for _, r := range queryRows(t, db, `SELECT to_jsonb(x)::text FROM public.`+name+` AS x`) {
			row := stamp.ReplaceAllStringFunc(ids.Replace(r[0]), func(m string) string {
				g := stamp.FindStringSubmatch(m)
				if at, err := time.Parse(time.RFC3339Nano, g[2]); err == nil && !at.Before(since) {
					return `"` + g[1] + `": "now"`
				}
				return m
			})
			out = append(out, table[0]+" "+row)
		}
	}
	slices.Sort(out)
	return out
}

func databaseNow(t *testing.T, db *sql.DB) time.Time {
	t.Helper()
	var now time.Time
	if err := db.QueryRowContext(t.Context(), `SELECT now()`).Scan(&now); err != nil {
		t.Fatal(err)
	}
	return now
}

func wantSameRows(t *testing.T, got, want []string) {
	t.Helper()
	for _, row := range got {
		if !slices.Contains(want, row) {
			t.Errorf("only in got: %s", row)
		}
	}
	for _, row := range want {
		if !slices.Contains(got, row) {
			t.Errorf("only in want: %s", row)
		}
	}
	if len(got) != len(want) {
		t.Errorf("%d rows, want %d", len(got), len(want))
	}
}

// modelValuesChanges are the rows of after that before does not have, marked "+", and the rows of
// before that after does not have, marked "-".
func modelValuesChanges(before, after []string) []string {
	var out []string
	for _, row := range before {
		if !slices.Contains(after, row) {
			out = append(out, "- "+row)
		}
	}
	for _, row := range after {
		if !slices.Contains(before, row) {
			out = append(out, "+ "+row)
		}
	}
	return out
}

// The migration changes the rows of testdata/model_values_changes.txt and no other row of any
// table, and a second run of its data statements changes none.
func TestModelValuesMoveIntoTheModelDeployment(t *testing.T) {
	t.Parallel()
	v := openModelValues(t)
	pool, db := v.pool, v.db
	// The rows name fixed times of January 2026, so a later time is one the database gave.
	since := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	before := dumpRows(t, db, since)
	mustUpThrough(t, db, modelValuesStep)
	migrated := dumpRows(t, db, since)
	want, err := os.ReadFile("testdata/model_values_changes.txt")
	if err != nil {
		t.Fatal(err)
	}
	wantSameRows(t, modelValuesChanges(before, migrated), strings.Split(strings.TrimSuffix(string(want), "\n"), "\n"))

	// The model revisions migrated before the column existed take the mark, and then a database whose
	// deployments are all migrated changes no row.
	mustExec(t, db, `UPDATE public.model_revisions SET model_definition_resolved = false`)
	for _, marked := range []string{"2", "0"} {
		notices := runModelValuesBlock(t, pool)
		wantSameRows(t, dumpRows(t, db, since), migrated)
		for _, want := range []string{
			"marked the model definition of " + marked + " model revisions migrated before as resolved",
			"migrated 0 model deployments with 0 model revisions",
		} {
			if !slices.Contains(notices, want) {
				t.Errorf("notices = %q, want %q", notices, want)
			}
		}
	}
	wantText(t, db, "false,false", withIDs(`SELECT string_agg(model_definition_resolved::text, ',')
		FROM public.model_revisions WHERE model_deployment_id = '{e7}'`))

	wantText(t, db, withIDs("{e1},{e2},{e3},{e5},{e7}"), `SELECT string_agg(id::text, ',' ORDER BY id::text) FROM public.model_deployments`)
	// A complete definition of main is resolved; an override, a JSON null and no definition are not.
	wantText(t, db, "1:true,2:true,3:false", withIDs(`SELECT string_agg(revision_number || ':' || model_definition_resolved, ',' ORDER BY revision_number)
		FROM public.model_revisions WHERE model_deployment_id = '{e1}'`))
	wantText(t, db, "false,false,false", withIDs(`SELECT string_agg(model_definition_resolved::text, ',')
		FROM public.model_revisions WHERE model_deployment_id IN ('{e2}', '{e3}', '{e5}')`))
	wantText(t, db, withIDs("{vf}|/models|weights|rw|{rv}|model.yaml|3|3|2"), withIDs(`SELECT concat_ws('|', r.model_vfolder_id,
		r.model_mount_destination, r.model_mount_subpath, r.model_mount_permission, r.runtime_variant_id, r.model_definition_path,
		(SELECT count(*) FROM public.model_revision_mounts m WHERE m.model_revision_id = r.id),
		(SELECT count(*) FROM public.model_revision_preset_values p WHERE p.model_revision_id = r.id) + 1,
		(SELECT count(*) FROM public.model_revision_resource_slots s WHERE s.model_revision_id = r.id))
		FROM public.model_revisions r WHERE r.deployment_revision_id = '{r1}'`))
	wantText(t, db, "model_deployment:accepted,model_deployment:pending,model_deployment:rejected,model_deployment:revoked",
		`SELECT string_agg(target_entity_type || ':' || status, ',' ORDER BY status) FROM public.entity_shares`)
	wantText(t, db, "model_deployment 1 name", `SELECT string_agg(concat_ws(' ', d.entity_type, c.permission, f.path), ',')
		FROM public.entity_memberships m JOIN public.virtual_entities d ON d.id = m.member_entity_id
		JOIN public.entity_membership_caps c ON c.membership_id = m.id JOIN public.entity_membership_fields f ON f.cap_id = c.id
		WHERE m.capped`)
}

func TestModelValuesMigrationCountsTheDefinitionItLeaves(t *testing.T) {
	t.Parallel()
	v := openModelValues(t)
	pool, db := v.pool, v.db
	addResolvedColumn(t, db)
	notices := runModelValuesBlock(t, pool)
	want := []string{
		"marked the model definition of 0 model revisions migrated before as resolved",
		"migrated 4 model deployments with 6 model revisions",
		"1 revisions have a model_definition_override and a model_definition, and the model revision takes the override only",
	}
	if !slices.Equal(notices, want) {
		t.Errorf("notices = %q, want %q", notices, want)
	}
}

func TestModelValuesMigrationOnAnEmptyDatabaseChangesNoRow(t *testing.T) {
	t.Parallel()
	db := openBefore(t, modelValuesStep)
	since := databaseNow(t, db)
	before := dumpRows(t, db, since)
	mustUpThrough(t, db, modelValuesStep)
	wantSameRows(t, dumpRows(t, db, since), before)
}

func TestModelValuesMigrationStopsOnADeploymentWithNoNode(t *testing.T) {
	t.Parallel()
	db := openModelValues(t).db
	mustExec(t, db, withIDs(`DELETE FROM public.entity_shares; DELETE FROM public.virtual_entities WHERE entity_type = 'deployment' AND entity_id = '{e2}'`))
	wantError(t, upThrough(t, db, modelValuesStep), "no node in the permission graph", withIDs("{e2}"))
	wantText(t, db, "1", `SELECT count(*)::text FROM public.model_deployments`)
}
