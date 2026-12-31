package migrate_test

import (
	"database/sql"
	"io/fs"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/stdlib"

	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/store/common/migrate"
	"github.com/lablup/backend.ai/migrations"
)

const head2610 = "c4f8a1d27e63"

const versionOneRows = "SELECT count(*) FROM public.goose_db_version WHERE version_id = 1"

// mainSchema returns a database with the schema of 0001 and no record of goose.
func mainSchema(t *testing.T) *sql.DB {
	t.Helper()
	db := openThrough(t, "initial_schema")
	mustExec(t, db, "DROP TABLE public.goose_db_version")
	return db
}

func setAlembicVersion(t *testing.T, db *sql.DB, revisions ...string) {
	t.Helper()
	mustExec(t, db, "CREATE TABLE public.alembic_version (version_num varchar(32) NOT NULL PRIMARY KEY)")
	for _, r := range revisions {
		mustExec(t, db, "INSERT INTO public.alembic_version (version_num) VALUES ($1)", r)
	}
}

func upApplied(t *testing.T, db *sql.DB) []string {
	t.Helper()
	applied, err := migrate.UpApplied(t.Context(), db, 0)
	if err != nil {
		t.Fatal(err)
	}
	return applied
}

func allMigrations(t *testing.T) []string {
	t.Helper()
	names, err := fs.Glob(migrations.Files, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(names)
	return names
}

func TestUpTakesOverDatabaseOfMain(t *testing.T) {
	t.Parallel()
	db := mainSchema(t)
	setAlembicVersion(t, db, head2610)

	if got, want := upApplied(t, db), allMigrations(t)[1:]; !slices.Equal(got, want) {
		t.Errorf("applied = %v, want %v", got, want)
	}
	if got := upApplied(t, db); len(got) != 0 {
		t.Errorf("second run applied %v", got)
	}
	if n := count(t, db, versionOneRows); n != 1 {
		t.Errorf("version 1 recorded %d times, want 1", n)
	}
}

// A run without alembic_version fails at 0001 and leaves the goose table with the version 0. With
// alembic_version added, the database is taken over.
func TestUpDoesNotRecordInitialWithoutAlembicVersion(t *testing.T) {
	t.Parallel()
	db := mainSchema(t)

	if _, err := migrate.UpApplied(t.Context(), db, 0); err == nil {
		t.Fatal("Up returned nil for tables without alembic_version")
	}
	if n := count(t, db, versionOneRows); n != 0 {
		t.Fatalf("version 1 recorded %d times, want 0", n)
	}

	setAlembicVersion(t, db, head2610)
	if got, want := upApplied(t, db), allMigrations(t)[1:]; !slices.Equal(got, want) {
		t.Errorf("applied after a failed run = %v, want %v", got, want)
	}
}

func TestUpRefusesOtherAlembicVersion(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		revisions []string
		found     string
		todo      string
	}{
		"26.10.2":  {[]string{"a7c41d9e2b58"}, "is a7c41d9e2b58", "Upgrade the database"},
		"26.4":     {[]string{"bd1bf0524350"}, "is bd1bf0524350", "Upgrade the database"},
		"no row":   {nil, "has no row", "Do not run `alembic upgrade head`"},
		"two rows": {[]string{head2610, "a7c41d9e2b58"}, "has the rows a7c41d9e2b58, " + head2610, "correct the rows"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db := mainSchema(t)
			setAlembicVersion(t, db, c.revisions...)
			const relations = "SELECT count(*) FROM pg_class WHERE relnamespace = 'public'::regnamespace"
			before := count(t, db, relations)

			_, err := migrate.UpApplied(t.Context(), db, 0)
			if err == nil {
				t.Fatal("Up returned nil")
			}
			t.Log(err)
			for _, want := range []string{"alembic_version " + c.found + ",", c.todo, head2610, "26.10.3", "was not changed"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not have %q", err, want)
				}
			}
			// The count covers the goose table and its sequence.
			if n := count(t, db, relations); n != before {
				t.Errorf("relations = %d, want %d", n, before)
			}
			if n := count(t, db, "SELECT count(*) FROM public.alembic_version"); n != len(c.revisions) {
				t.Errorf("alembic_version rows = %d, want %d", n, len(c.revisions))
			}
		})
	}
}

func TestConcurrentUpRecordsInitialOnce(t *testing.T) {
	t.Parallel()
	pool := migrationtest.NewFrom(t, migrationFiles(t, "initial_schema", true))
	dbs := []*sql.DB{stdlib.OpenDBFromPool(pool), stdlib.OpenDBFromPool(pool)}
	for _, db := range dbs {
		t.Cleanup(func() { _ = db.Close() })
	}
	mustExec(t, dbs[0], "DROP TABLE public.goose_db_version")
	setAlembicVersion(t, dbs[0], head2610)

	applied := make([][]string, len(dbs))
	errs := make([]error, len(dbs))
	var wg sync.WaitGroup
	for i, db := range dbs {
		wg.Go(func() { applied[i], errs[i] = migrate.UpApplied(t.Context(), db, 0) })
	}
	wg.Wait()

	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if n, want := len(applied[0])+len(applied[1]), len(allMigrations(t))-1; n != want {
		t.Errorf("applied %d files in both runs, want %d", n, want)
	}
	if n := count(t, dbs[0], versionOneRows); n != 1 {
		t.Errorf("version 1 recorded %d times, want 1", n)
	}
}
