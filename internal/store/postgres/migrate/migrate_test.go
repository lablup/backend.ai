package migrate_test

import (
	"database/sql"
	"testing"

	"github.com/jackc/pgx/v5/stdlib"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/store/postgres/migrate"
)

func openEmpty(t *testing.T) *sql.DB {
	t.Helper()
	pool := dbtest.NewEmpty(t)
	db := stdlib.OpenDBFromPool(pool)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestUpAppliesEmbeddedMigrations(t *testing.T) {
	db := openEmpty(t)
	ctx := t.Context()

	if err := migrate.Up(ctx, db); err != nil {
		t.Fatal(err)
	}

	var n int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM public.goose_db_version WHERE version_id = 1 AND is_applied").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("goose_db_version rows for version 1 = %d, want 1", n)
	}
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM public.domains").Scan(&n); err != nil {
		t.Fatalf("domains table is missing: %v", err)
	}
	if err := db.QueryRowContext(ctx, "SELECT public.uuid_generate_v7()::text").Scan(new(string)); err != nil {
		t.Fatalf("uuid_generate_v7 is missing: %v", err)
	}
}

func TestUpIsIdempotent(t *testing.T) {
	db := openEmpty(t)
	ctx := t.Context()

	for range 2 {
		if err := migrate.Up(ctx, db); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM public.goose_db_version WHERE version_id = 1").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("version 1 recorded %d times, want 1", n)
	}
}

func TestStatus(t *testing.T) {
	db := openEmpty(t)
	ctx := t.Context()

	before, err := migrate.Status(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if len(before) == 0 || before[0].Version != 1 || before[0].Applied {
		t.Fatalf("status before Up = %+v, want version 1 not applied", before)
	}

	if err := migrate.Up(ctx, db); err != nil {
		t.Fatal(err)
	}
	after, err := migrate.Status(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if !after[0].Applied || after[0].AppliedAt.IsZero() {
		t.Fatalf("status after Up = %+v, want version 1 applied", after)
	}
}
