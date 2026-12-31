// Package dbtest gives a test of queries an isolated PostgreSQL database with the schema of the
// migrations and the rows of dbtest/seed/minimum, none of the other rows the migrations insert.
// The database of ReadOnly per template is kept as `ro_*`; drop the stale ones with
// `DROP DATABASE`. The databases are made by dbtest/testdb and their templates by
// dbtest/templatedb. A test of the migrations, and one that runs the product on an installed
// database, uses dbtest/migrationtest.
package dbtest

import (
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest/seed/minimum"
	"github.com/lablup/backend.ai/internal/dbtest/templatedb"
	"github.com/lablup/backend.ai/internal/dbtest/testdb"
	"github.com/lablup/backend.ai/migrations"
)

// usesEnv holds the lines of Uses in the environment of the test binary.
const usesEnv = "BACKENDAI_DBTEST_USES"

// Uses records the schema the tests of the binary read: a line `<table> <hash>` per table, or
// `schema <hash>` for all of it. `go generate ./tools/dbuses` writes the call, so the binary
// changes with a table and its tests run again. New and ReadOnly fail without it.
func Uses(lines ...string) {
	// Setenv fails only on a NUL byte, and then requireUses fails the test.
	_ = os.Setenv(usesEnv, strings.Join(lines, "\n"))
}

func requireUses(t *testing.T) {
	t.Helper()
	if os.Getenv(usesEnv) == "" {
		t.Fatal("the package does not register the tables it uses: run `go generate ./tools/dbuses` and commit uses_gen_test.go")
	}
}

// New returns a pool on a new database with the schema of the migrations and the rows of
// dbtest/seed/minimum. The test is skipped
// under `-short` or without TEST_DATABASE_URL (a failure when CI is set). The pool is
// closed and the database dropped on test cleanup; it can be called from a t.Parallel test.
func New(t *testing.T) *pgxpool.Pool {
	t.Helper()
	requireUses(t)
	return testdb.New(t, template(t))
}

// InTx runs fn in a transaction on pool. It commits when fn returns nil and rolls back
// otherwise; the error of fn is returned as is.
func InTx(t *testing.T, pool *pgxpool.Pool, fn func(pgx.Tx) error) error {
	t.Helper()
	return pgx.BeginFunc(t.Context(), pool, fn)
}

// InTxValue is InTx for a function that returns a value; the value is the zero value when
// the transaction does not commit.
func InTxValue[T any](t *testing.T, pool *pgxpool.Pool, fn func(pgx.Tx) (T, error)) (T, error) {
	t.Helper()
	var out T
	err := pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
		v, err := fn(tx)
		out = v
		return err
	})
	if err != nil {
		var zero T
		return zero, err
	}
	return out, nil
}

// NewEmpty is New without the migrations: the database has no tables.
func NewEmpty(t *testing.T) *pgxpool.Pool {
	t.Helper()
	return testdb.New(t, testdb.Template{})
}

// URL returns the connection URL of the database of pool, which New, NewEmpty or ReadOnly returned.
func URL(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	return testdb.URL(t, pool)
}

// ReadOnly returns a pool on the database, as New makes it, that the tests of every
// package and process share. It is for a test that writes nothing, such as a check of query plans.
// The test is skipped as with New. The pool is closed on test cleanup and the database is kept.
//
// The database and the sessions of the pool default to read-only transactions, so a write is an
// error. This does not stop a test that asks for a read-write transaction (`SET
// default_transaction_read_only = off`, `BEGIN READ WRITE`); such a test must use New. A read-only
// transaction also allows `ANALYZE`, `VACUUM` and `REINDEX`, which change the database for every
// test: a test that needs one of them uses New.
func ReadOnly(t *testing.T) *pgxpool.Pool {
	t.Helper()
	requireUses(t)
	return testdb.ReadOnly(t, template(t))
}

// template is the template of the embedded migrations and the minimum rows.
func template(t *testing.T) testdb.Template {
	t.Helper()
	tmpl, err := templatedb.WithRows(migrations.Files, minimum.SQL())
	if err != nil {
		t.Fatal(err)
	}
	return tmpl
}
