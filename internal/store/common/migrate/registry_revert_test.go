package migrate_test

import (
	"slices"
	"testing"

	"github.com/lablup/backend.ai/internal/store/common/migrate"
)

const columnsQuery = `SELECT column_name || ' ' || data_type FROM information_schema.columns
	WHERE table_schema = 'public' AND table_name = $1 ORDER BY ordinal_position`

// The migrations have no Down section (migrations/AGENTS.md). What they add is removed and
// what they took away is added back by the statements below, in a transaction that is rolled
// back here: the columns of `main` return with their types.
func TestRegistryMigrationsCanBeReverted(t *testing.T) {
	db := openEmpty(t)
	ctx := t.Context()
	if err := migrate.Up(ctx, db); err != nil {
		t.Fatal(err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, q := range []string{
		// 0011
		`ALTER TABLE public.container_registries DROP COLUMN settings, DROP COLUMN credential_id, DROP COLUMN webhook_secret_hash`,
		`DROP TABLE public.credentials`,
		`ALTER TABLE public.container_registries DROP CONSTRAINT uq_container_registries_registry_name_namespace`,
		`ALTER INDEX public.ix_container_registries_namespace RENAME TO ix_container_registries_project`,
		`ALTER TABLE public.container_registries RENAME COLUMN namespace TO project`,
		`ALTER TABLE public.container_registries ADD COLUMN username character varying(255), ADD COLUMN password character varying, ADD COLUMN extra json,
			ALTER COLUMN type SET DEFAULT 'docker'`,
		// 0010
		`ALTER TABLE public.images DROP COLUMN desired_state, DROP COLUMN state, DROP COLUMN deleted_at, DROP COLUMN updated_at,
			ADD COLUMN status character varying(64) DEFAULT 'ALIVE' NOT NULL`,
		`DROP INDEX public.ix_images_created_at`,
		`CREATE INDEX ix_images_created_at ON public.images USING btree (created_at)`,
		`ALTER TABLE public.container_registries DROP COLUMN desired_state, DROP COLUMN state, DROP COLUMN created_at, DROP COLUMN updated_at,
			ALTER COLUMN ssl_verify DROP NOT NULL`,
	} {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	columns := func(table string) []string {
		rows, err := tx.QueryContext(ctx, columnsQuery, table)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = rows.Close() }()
		var out []string
		for rows.Next() {
			var c string
			if err := rows.Scan(&c); err != nil {
				t.Fatal(err)
			}
			out = append(out, c)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return out
	}
	want := []string{
		"id uuid", "url character varying", "registry_name character varying", "type character varying",
		"is_global boolean", "ssl_verify boolean", "project character varying",
		"username character varying", "password character varying", "extra json",
	}
	got := columns("container_registries")
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("container_registries columns = %v, want %v", got, want)
	}
	if !slices.Contains(columns("images"), "status character varying") {
		t.Error("images.status is not back")
	}
}
