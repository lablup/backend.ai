package migrate_test

import (
	"database/sql"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
)

const presetFrontendsStep = "preset_ingress_frontends"

// openPresets is a database before the step, with no check of foreign keys, so that a preset
// names no runtime variant and no image.
func openPresets(t *testing.T) (*sql.DB, *[]string) {
	t.Helper()
	pool := migrationtest.NewFrom(t, migrationFiles(t, presetFrontendsStep, false))
	notices := new([]string)
	cfg := pool.Config().ConnConfig.Copy()
	cfg.OnNotice = func(_ *pgconn.PgConn, n *pgconn.Notice) { *notices = append(*notices, n.Message) }
	db := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { _ = db.Close() })
	// One connection for the session setting.
	db.SetMaxOpenConns(1)
	mustExec(t, db, `SET session_replication_role = replica`)
	return db, notices
}

// addPreset adds a preset with the public setting open, an SQL value.
func addPreset(t *testing.T, db *sql.DB, name, open string) string {
	t.Helper()
	return queryID(t, db, `INSERT INTO public.deployment_revision_presets (runtime_variant_id, name, rank, image_id, open_to_public)
		VALUES (gen_random_uuid(), $1, 1, gen_random_uuid(), `+open+`) RETURNING id`, name)
}

// presetFrontends is whether the preset specifies a list and its items, the groups by their
// purpose.
func presetFrontends(t *testing.T, db *sql.DB, name string) string {
	t.Helper()
	return queryText(t, db, `SELECT CASE WHEN p.ingress_frontends_specified THEN
			coalesce((SELECT string_agg(g.purpose || ':' || coalesce(f.target_port::text, 'first'), ',' ORDER BY f.position)
				FROM public.deployment_revision_preset_ingress_frontends f
				JOIN public.ingress_gateway_groups g ON g.id = f.ingress_gateway_group_id AND g.is_default
				WHERE f.deployment_revision_preset_id = p.id), 'none')
			ELSE 'unspecified' END
		FROM public.deployment_revision_presets p WHERE p.name = '`+name+`'`)
}

// An open preset takes the default public group, a closed one the default authenticated group
// and one with no setting is not specified; the setting is dropped.
func TestMigration0146PresetFrontendsAreMadeFromThePublicSetting(t *testing.T) {
	t.Parallel()
	db, notices := openPresets(t)
	cases := []struct{ name, open, want string }{
		{"open", "true", "public:first"},
		{"closed", "false", "authenticated:first"},
		{"empty", "NULL", "unspecified"},
	}
	for _, c := range cases {
		addPreset(t, db, c.name, c.open)
	}

	mustUpThrough(t, db, presetFrontendsStep)

	for _, c := range cases {
		if got := presetFrontends(t, db, c.name); got != c.want {
			t.Errorf("%s = %q, want %q", c.name, got, c.want)
		}
	}
	const notice = "2 deployment revision presets hold an ingress frontend of a default group"
	if !slices.Contains(*notices, notice) {
		t.Errorf("notices = %q, want %q", *notices, notice)
	}
	if got := queryText(t, db, `SELECT count(*)::text FROM information_schema.columns
		WHERE table_name = 'deployment_revision_presets' AND column_name = 'open_to_public'`); got != "0" {
		t.Errorf("open_to_public is left")
	}
}

// With no default group of its setting a preset stops the file, which changes nothing, and
// applies once the group is the default. A preset with no setting does not stop it.
func TestMigration0146PresetFrontendsWithNoDefaultGroup(t *testing.T) {
	t.Parallel()
	db, _ := openPresets(t)
	mustExec(t, db, `UPDATE public.ingress_gateway_groups SET is_default = false`)
	open := addPreset(t, db, "open", "true")
	closed := addPreset(t, db, "closed", "false")
	empty := addPreset(t, db, "empty", "NULL")

	err := upThrough(t, db, presetFrontendsStep)
	if err == nil || !strings.Contains(err.Error(), open+" (public)") || !strings.Contains(err.Error(), closed+" (authenticated)") ||
		strings.Contains(err.Error(), empty) {
		t.Fatalf("err = %v", err)
	}
	if got := queryText(t, db, `SELECT open_to_public::text FROM public.deployment_revision_presets WHERE name = 'open'`); got != "true" {
		t.Errorf("open_to_public = %q", got)
	}
	mustExec(t, db, `UPDATE public.ingress_gateway_groups SET is_default = true WHERE purpose IN ('public', 'authenticated')`)
	mustUpThrough(t, db, presetFrontendsStep)
}
