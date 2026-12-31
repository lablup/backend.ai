// Package migrationtest gives a test of the migrations a database that a chosen set of migration
// files made. The tests of migrations that need the server or a store of an entity are here too.
package migrationtest

import (
	"io/fs"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest/templatedb"
	"github.com/lablup/backend.ai/internal/dbtest/testdb"
)

// NewFrom is dbtest.New with the migration files of files in place of the embedded ones: the
// database is copied from a template of those files, which is built once per content. The files are
// goose migrations in the root of files.
func NewFrom(t *testing.T, files fs.FS) *pgxpool.Pool {
	t.Helper()
	tmpl, err := templatedb.Of(files)
	if err != nil {
		t.Fatal(err)
	}
	return testdb.New(t, tmpl)
}

// NewSeeded is NewFrom for a database that starts from rows: the template applies the migrations of
// before, runs seed, then applies the migrations of through (which holds the files of before and
// the ones after them). The template is built once per content of the three. A seed that has a row
// of every table a later migration reads lets each test copy the database after those migrations
// instead of applying them again.
func NewSeeded(t *testing.T, before fs.FS, seed string, through fs.FS) *pgxpool.Pool {
	t.Helper()
	tmpl, err := templatedb.Seeded(before, seed, through)
	if err != nil {
		t.Fatalf("migrationtest.NewSeeded: %v", err)
	}
	return testdb.New(t, tmpl)
}
