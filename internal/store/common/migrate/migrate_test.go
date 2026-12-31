package migrate_test

import (
	"database/sql"
	"fmt"
	"io/fs"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3/lock"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/store/common/migrate"
	"github.com/lablup/backend.ai/migrations"
)

func openEmpty(t *testing.T) *sql.DB {
	t.Helper()
	pool := dbtest.NewEmpty(t)
	db := stdlib.OpenDBFromPool(pool)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// openFrom opens a new database with the migrations of files applied, copied from a template.
func openFrom(t *testing.T, files fs.FS) *sql.DB {
	t.Helper()
	pool := migrationtest.NewFrom(t, files)
	db := stdlib.OpenDBFromPool(pool)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// openThrough returns a database with the migrations applied through the file named
// NNNN_<name>.sql, copied from a template. A test of that migration with no rows opens it and applies
// nothing more.
func openThrough(t *testing.T, name string) *sql.DB {
	t.Helper()
	return openFrom(t, migrationFiles(t, name, true))
}

// openBefore is openThrough without the file NNNN_<name>.sql: a test that adds rows before that
// migration applies it with mustUpThrough.
func openBefore(t *testing.T, name string) *sql.DB {
	t.Helper()
	return openFrom(t, migrationFiles(t, name, false))
}

// openSeeded returns a database copied from a template that holds the migrations before the file
// <start>, the rows of seed, and the migrations up to the file before <advance>. The seed is in the
// shape before <start>. A test adds its rows and applies the migrations from <advance> on, so it
// does not apply the ones between again.
func openSeeded(t *testing.T, start, seed, advance string) *sql.DB {
	t.Helper()
	pool := migrationtest.NewSeeded(t, migrationFiles(t, start, false), seed, migrationFiles(t, advance, false))
	db := stdlib.OpenDBFromPool(pool)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestUpAppliesEmbeddedMigrations(t *testing.T) {
	t.Parallel()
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

// TestUpIsIdempotent applies two files twice: the files of the first Up are the ones the second
// finds applied, whatever their number.
func TestUpIsIdempotent(t *testing.T) {
	t.Parallel()
	db := openEmpty(t)
	ctx := t.Context()
	files := twoMigrations(t, fixedSecond)

	for range 2 {
		if err := migrate.UpFS(ctx, db, files); err != nil {
			t.Fatal(err)
		}
	}
	for _, version := range []int{1, 2} {
		if n := count(t, db, fmt.Sprintf("SELECT count(*) FROM public.goose_db_version WHERE version_id = %d", version)); n != 1 {
			t.Fatalf("version %d recorded %d times, want 1", version, n)
		}
	}
}

func TestStatus(t *testing.T) {
	t.Parallel()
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

const failingSecond = `-- +goose Up
CREATE TABLE public.partial_probe (id integer);
INSERT INTO public.no_such_table (id) VALUES (1);
`

const fixedSecond = `-- +goose Up
CREATE TABLE public.partial_probe (id integer);
`

func twoMigrations(t *testing.T, second string) fs.FS {
	t.Helper()
	first, err := fs.ReadFile(migrations.Files, "0001_initial_schema.sql")
	if err != nil {
		t.Fatal(err)
	}
	return fstest.MapFS{
		"0001_initial_schema.sql": {Data: first},
		"0002_probe.sql":          {Data: []byte(second)},
	}
}

func count(t *testing.T, db *sql.DB, query string) int {
	t.Helper()
	var n int
	if err := db.QueryRowContext(t.Context(), query).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestUpFailingMigrationLeavesNothingApplied(t *testing.T) {
	t.Parallel()
	db := openEmpty(t)
	ctx := t.Context()

	if err := migrate.UpFS(ctx, db, twoMigrations(t, failingSecond)); err == nil {
		t.Fatal("Up returned nil for a failing migration")
	}

	if n := count(t, db, "SELECT count(*) FROM public.goose_db_version WHERE version_id = 1 AND is_applied"); n != 1 {
		t.Fatalf("version 1 rows = %d, want 1", n)
	}
	if n := count(t, db, "SELECT count(*) FROM public.goose_db_version WHERE version_id = 2"); n != 0 {
		t.Fatalf("version 2 rows = %d, want 0", n)
	}
	if n := count(t, db, "SELECT count(*) FROM pg_catalog.pg_tables WHERE schemaname = 'public' AND tablename = 'partial_probe'"); n != 0 {
		t.Fatalf("partial_probe tables = %d, want 0", n)
	}
}

func TestUpAppliesFixedMigrationAfterFailure(t *testing.T) {
	t.Parallel()
	db := openEmpty(t)
	ctx := t.Context()

	if err := migrate.UpFS(ctx, db, twoMigrations(t, failingSecond)); err == nil {
		t.Fatal("Up returned nil for a failing migration")
	}
	if err := migrate.UpFS(ctx, db, twoMigrations(t, fixedSecond)); err != nil {
		t.Fatal(err)
	}

	if n := count(t, db, "SELECT count(*) FROM public.goose_db_version WHERE version_id = 2 AND is_applied"); n != 1 {
		t.Fatalf("version 2 rows = %d, want 1", n)
	}
	if n := count(t, db, "SELECT count(*) FROM pg_catalog.pg_tables WHERE schemaname = 'public' AND tablename = 'partial_probe'"); n != 1 {
		t.Fatalf("partial_probe tables = %d, want 1", n)
	}
}

func TestUpAppliedFailsWhenTheLockStaysHeldPastTheWait(t *testing.T) {
	t.Parallel()
	db := openEmpty(t)
	ctx := t.Context()
	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		t.Fatal(err)
	}
	holder, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Close() }()
	if err := locker.SessionLock(ctx, holder); err != nil {
		t.Fatal(err)
	}
	if _, err := migrate.UpApplied(ctx, db, time.Second); err == nil {
		t.Fatal("UpApplied returned while another session held the lock, want an error after the wait")
	}
	if err := locker.SessionUnlock(ctx, holder); err != nil {
		t.Fatal(err)
	}
	applied, err := migrate.UpApplied(ctx, db, time.Second)
	if err != nil || len(applied) == 0 {
		t.Fatalf("UpApplied after the release = %v, %v; want the migrations applied", applied, err)
	}
}
