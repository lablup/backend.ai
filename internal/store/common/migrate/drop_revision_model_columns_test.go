package migrate_test

import (
	"database/sql"
	"io/fs"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/migrations"
)

const dropModelColumnsStep = "drop_revision_model_columns"

const (
	movedRevision   = "0192b000-0000-7000-8000-0000000000a1"
	noModelRevision = "0192b000-0000-7000-8000-0000000000a2"
	apiRevision     = "0192b000-0000-7000-8000-0000000000a3"
)

// dropColumnsRows are a revision whose model revision holds its model values, one that holds no
// model value and has no model revision, and one made with the model deployment API, whose mount
// is in its model revision only. The rows they name exist, but not the owners of those.
const dropColumnsRows = `
SET session_replication_role = replica;
INSERT INTO public.runtime_variants (id, name, default_model_definition) VALUES ('{variant}', 'v', '{}');
INSERT INTO public.vfolders (id, name, project_id, storage_volume_id, quota_scope_id, usage_mode, default_mount_permission, cloneable, state)
	VALUES ('{folder}', 'm', gen_random_uuid(), gen_random_uuid(), 'project:x', 'model', 'ro', false, 'ready');
INSERT INTO public.deployment_revision_presets (id, runtime_variant_id, name, rank, image_id, resource_opts)
	VALUES ('{preset}', '{variant}', 'p', 1, gen_random_uuid(), '{}');
INSERT INTO public.runtime_variant_presets (id, runtime_variant_id, name, rank, preset_target, value_type, key)
	VALUES ('{value}', '{variant}', 'a', 1, 'env', 'str', 'A');
INSERT INTO public.deployment_revisions (id, deployment_id, revision_number, runtime_variant_id, model_vfolder_id, revision_preset_id,
	model_definition_path, model_mount_destination, model_mount_subpath, model_mount_permission, model_definition) VALUES
	('{a1}', '{dep}', 1, '{variant}', '{folder}', '{preset}', 'm.yaml', '/opt', 'weights', 'rw', '{"models":[]}'),
	('{a2}', '{dep}', 2, NULL, NULL, NULL, NULL, '/models', NULL, 'ro', 'null'),
	('{a3}', '{dep}', 3, NULL, NULL, NULL, NULL, '/models', NULL, 'ro', NULL);
INSERT INTO public.model_revisions (model_deployment_id, revision_number, deployment_revision_id, runtime_variant_id, model_vfolder_id,
	revision_preset_id, model_definition_path, model_mount_destination, model_mount_subpath, model_mount_permission, model_definition_override) VALUES
	('{dep}', 1, '{a1}', '{variant}', '{folder}', '{preset}', 'm.yaml', '/opt', 'weights', 'rw', '{"models":[]}'),
	('{dep}', 3, '{a3}', '{variant}', '{folder}', NULL, NULL, '/opt', 'weights', 'rw', '{"models":[]}');
INSERT INTO public.deployment_revision_runtime_variant_preset_values (deployment_revision_id, runtime_variant_preset_id, preset_target, value_type, key, value)
	VALUES ('{a1}', '{value}', 'env', 'str', 'A', '1');
INSERT INTO public.model_revision_preset_values (model_revision_id, runtime_variant_preset_id, preset_target, value_type, key, value)
	SELECT id, '{value}', 'env', 'str', 'A', '1' FROM public.model_revisions WHERE deployment_revision_id = '{a1}';
SET session_replication_role = origin;
`

func openBeforeDrop(t *testing.T) *sql.DB {
	t.Helper()
	db := openBefore(t, dropModelColumnsStep)
	mustExec(t, db, strings.NewReplacer(
		"{a1}", movedRevision, "{a2}", noModelRevision, "{a3}", apiRevision,
		"{dep}", "0192b000-0000-7000-8000-0000000000d1", "{variant}", "0192b000-0000-7000-8000-0000000000c1",
		"{folder}", "0192b000-0000-7000-8000-0000000000c2", "{preset}", "0192b000-0000-7000-8000-0000000000c3",
		"{value}", "0192b000-0000-7000-8000-0000000000c4").Replace(dropColumnsRows))
	return db
}

// A case changes one value on one side, with the foreign keys off for a row that does not exist.
func TestMigration0120DropModelColumnsStopsOnAValueNoModelRevisionHolds(t *testing.T) {
	t.Parallel()
	const (
		revision = "UPDATE public.deployment_revisions SET "
		model    = "UPDATE public.model_revisions SET "
		ofMoved  = " WHERE deployment_revision_id = '" + movedRevision + "'"
		value    = "UPDATE public.model_revision_preset_values SET "
		ofOther  = " WHERE id = '" + noModelRevision + "'"
	)
	cases := map[string]struct{ mutation, id, fix string }{
		"a runtime variant of a revision with no model revision": {
			revision + "runtime_variant_id = gen_random_uuid()" + ofOther, noModelRevision,
			revision + "runtime_variant_id = NULL" + ofOther,
		},
		"a mount destination of a revision with no model revision": {
			revision + "model_mount_destination = '/opt'" + ofOther, noModelRevision,
			revision + "model_mount_destination = '/models'" + ofOther,
		},
		"another runtime variant": {
			model + "runtime_variant_id = gen_random_uuid()" + ofMoved, movedRevision,
			model + "runtime_variant_id = '0192b000-0000-7000-8000-0000000000c1'" + ofMoved,
		},
		"another model folder": {
			model + "model_vfolder_id = gen_random_uuid()" + ofMoved, movedRevision,
			model + "model_vfolder_id = '0192b000-0000-7000-8000-0000000000c2'" + ofMoved,
		},
		"another definition path": {
			model + "model_definition_path = 'n.yaml'" + ofMoved, movedRevision,
			model + "model_definition_path = 'm.yaml'" + ofMoved,
		},
		"another revision preset": {
			model + "revision_preset_id = NULL" + ofMoved, movedRevision,
			model + "revision_preset_id = '0192b000-0000-7000-8000-0000000000c3'" + ofMoved,
		},
		"another mount destination": {
			model + "model_mount_destination = '/models'" + ofMoved, movedRevision,
			model + "model_mount_destination = '/opt'" + ofMoved,
		},
		"another mount subpath": {
			model + "model_mount_subpath = NULL" + ofMoved, movedRevision,
			model + "model_mount_subpath = 'weights'" + ofMoved,
		},
		"another mount permission": {
			model + "model_mount_permission = 'ro'" + ofMoved, movedRevision,
			model + "model_mount_permission = 'rw'" + ofMoved,
		},
		"another definition override": {
			revision + `model_definition_override = '{"models":[{"name":"o"}]}' WHERE id = '` + movedRevision + "'", movedRevision,
			revision + "model_definition_override = NULL WHERE id = '" + movedRevision + "'",
		},
		"a definition the model revision has not": {
			model + "model_definition_override = NULL" + ofMoved, movedRevision,
			model + `model_definition_override = '{"models":[]}'` + ofMoved,
		},
		"a definition under a JSON null override": {
			revision + "model_definition_override = 'null' WHERE id = '" + movedRevision + "'; " + model + "model_definition_override = 'null'" + ofMoved, movedRevision,
			model + `model_definition_override = '{"models":[]}'` + ofMoved,
		},
		"another preset value":  {value + "value = '2'", movedRevision, value + "value = '1'"},
		"another preset target": {value + "preset_target = 'args'", movedRevision, value + "preset_target = 'env'"},
		"another value type":    {value + "value_type = 'int'", movedRevision, value + "value_type = 'str'"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db := openBeforeDrop(t)
			mustExec(t, db, "SET session_replication_role = replica; "+c.mutation+"; SET session_replication_role = origin")
			wantError(t, upThrough(t, db, dropModelColumnsStep), "1 rows", c.id)
			mustExec(t, db, "SET session_replication_role = replica; "+c.fix+"; SET session_replication_role = origin")
			mustUpThrough(t, db, dropModelColumnsStep)
		})
	}
}

func TestMigration0120DropModelColumnsKeepsTheValuesInTheModelRevisions(t *testing.T) {
	t.Parallel()
	db := openBeforeDrop(t)
	mustUpThrough(t, db, dropModelColumnsStep)
	wantText(t, db, "true", `SELECT model_definition_resolved::text FROM public.model_revisions WHERE deployment_revision_id = '`+movedRevision+`'`)
	wantText(t, db, "0", `SELECT count(*)::text FROM information_schema.columns WHERE table_schema = 'public'
		AND table_name = 'deployment_revisions' AND (column_name LIKE 'model\_%' OR column_name IN ('runtime_variant_id', 'revision_preset_id'))`)
	wantText(t, db, "0", `SELECT count(*)::text FROM information_schema.tables WHERE table_name = 'deployment_revision_runtime_variant_preset_values'`)
}

// A purge of the folder or of a preset empties both sides.
func TestMigration0120DropModelColumnsPassesAfterWhatTheRevisionsNameIsRemoved(t *testing.T) {
	t.Parallel()
	db := openBeforeDrop(t)
	mustExec(t, db, `DELETE FROM public.vfolders`)
	mustExec(t, db, `DELETE FROM public.deployment_revision_presets`)
	mustExec(t, db, `DELETE FROM public.runtime_variant_presets`)
	mustUpThrough(t, db, dropModelColumnsStep)
}

func TestMigration0120DropModelColumnsCountsTheDefinitionItDrops(t *testing.T) {
	t.Parallel()
	pool := migrationtest.NewFrom(t, migrationFiles(t, dropModelColumnsStep, false))
	db := stdlib.OpenDBFromPool(pool)
	t.Cleanup(func() { _ = db.Close() })
	mustExec(t, db, `SET session_replication_role = replica;
		INSERT INTO public.deployment_revisions (id, deployment_id, revision_number, model_definition, model_definition_override)
			VALUES ('`+movedRevision+`', gen_random_uuid(), 1, '{"models":[]}', '{"models":[{"name":"o"}]}');
		INSERT INTO public.model_revisions (model_deployment_id, revision_number, deployment_revision_id, model_definition_override)
			VALUES (gen_random_uuid(), 1, '`+movedRevision+`', '{"models":[{"name":"o"}]}');
		SET session_replication_role = origin`)
	file, err := fs.ReadFile(migrations.Files, "0120_drop_revision_model_columns.sql")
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
	want := "dropped the model_definition under a model_definition_override of 1 deployment revisions"
	if !slices.Contains(notices, want) {
		t.Errorf("notices = %q, want %q", notices, want)
	}
}

// The values 0111 and 0112 moved are not reported: the four revisions that are are the rows of the
// fixture made by hand, which hold another value than their model revision or have none.
func TestMigration0120DropModelColumnsAfterTheModelValuesMove(t *testing.T) {
	t.Parallel()
	db := openModelValues(t).db
	byHand := []string{
		"0192b000-0000-7000-8000-000000000057", "0192b000-0000-7000-8000-0000000000e6",
		"0192b000-0000-7000-8000-0000000000e7", "0192b000-0000-7000-8000-0000000000e8",
	}
	wantError(t, upThrough(t, db, dropModelColumnsStep), append([]string{"4 rows"}, byHand...)...)
	mustExec(t, db, `UPDATE public.deployment_revisions SET runtime_variant_id = NULL, model_vfolder_id = NULL,
		model_definition = NULL, model_definition_override = NULL WHERE id IN ('`+strings.Join(byHand, "', '")+`')`)
	mustUpThrough(t, db, dropModelColumnsStep)
}
