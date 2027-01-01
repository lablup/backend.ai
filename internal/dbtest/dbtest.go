// Package dbtest gives a test of queries an isolated PostgreSQL database with the schema of the
// migrations and the rows of dbtest/seed/minimum, none of the other rows the migrations insert.
// The database of ReadOnly per template is kept as `ro_*`; drop the stale ones with
// `DROP DATABASE`. The databases are made by dbtest/testdb and their templates by
// tools/dbtemplate, which this package runs with `go run`: it does not import the migrations. A
// test of the migrations, and one that runs the product on an installed database, uses
// dbtest/migrationtest.
package dbtest

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/multitracer"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest/testdb"
)

const (
	// usesEnv holds the lines of Uses in the environment of the test binary.
	usesEnv = "BACKENDAI_DBTEST_USES"
	// templateEnv holds the name of the template in the environment of the test binary, once the
	// builder has printed it.
	templateEnv = "BACKENDAI_DBTEST_TEMPLATE"
	// builder is the command that makes the template.
	builder = "github.com/lablup/backend.ai/tools/dbtemplate"
	// builderTimeout bounds the compilation of the builder, its wait for the lock of the template
	// and the build.
	builderTimeout = 10 * time.Minute
)

// Uses records what the tests of the binary read: a line `<table> <hash>` per table or
// `schema <hash>` for all of them, and `template <hash>` for what builds the template.
// `go generate ./tools/dbuses` writes the call, so the binary changes with one of them and its
// tests run again. New and ReadOnly fail without it.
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
//
// In a package that registers tables, a test that passes fails on cleanup when it accessed a
// table the package does not register (usage.unregistered says which tables are left out). The
// statements of the pool, and of a pool or connection made from its Config, are seen by name
// (a test adds a tracer of its own with Trace); a connection a test opens by URL is seen by
// the statistics of the database only.
func New(t *testing.T) *pgxpool.Pool {
	t.Helper()
	requireUses(t)
	if _, ok := registeredTables(); !ok {
		return testdb.New(t, template(t))
	}
	sql := newStatements()
	pool := testdb.New(t, template(t), func(c *pgxpool.Config) { c.ConnConfig.Tracer = sql })
	u := watch(t, pool, sql)
	t.Cleanup(func() { u.check(t) })
	return pool
}

// Trace adds tracer to the configuration, after the one it has. A test that traces a pool it
// makes from the Config of a pool of New calls it, so New still sees the statements.
func Trace(cfg *pgxpool.Config, tracer pgx.QueryTracer) {
	if cfg.ConnConfig.Tracer == nil {
		cfg.ConnConfig.Tracer = tracer
		return
	}
	cfg.ConnConfig.Tracer = multitracer.New(cfg.ConnConfig.Tracer, tracer)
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

// template is the template of the migration files and the minimum rows of the worktree.
func template(t *testing.T) testdb.Template {
	t.Helper()
	// Skips before the builder runs.
	adminURL := testdb.AdminURL(t)
	name := os.Getenv(templateEnv)
	if name == "" {
		ctx, cancel := context.WithTimeout(t.Context(), builderTimeout)
		defer cancel()
		var err error
		if name, err = buildTemplate(ctx, adminURL); err != nil {
			t.Fatal(err)
		}
	}
	return testdb.Template{Name: name}
}

// buildTemplate runs the builder once per process: the tests that wait for the lock take the name
// the first one stored.
func buildTemplate(ctx context.Context, adminURL string) (string, error) {
	conn, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		return "", fmt.Errorf("connect to the test database server: %w", err)
	}
	// Closing releases the lock.
	defer func() { _ = conn.Close(context.Background()) }()
	if err := testdb.Lock(ctx, conn, "dbtest builder "+strconv.Itoa(os.Getpid())); err != nil {
		return "", err
	}
	if name := os.Getenv(templateEnv); name != "" {
		return name, nil
	}
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "go", "run", builder)
	cmd.Stderr = &stderr
	// The builder is a child of `go run`, which a cancel does not stop.
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("go run %s: %w\n%s", builder, err, stderr.String())
	}
	name := strings.TrimSpace(string(out))
	if name == "" {
		return "", errors.New("the builder printed no name")
	}
	return name, os.Setenv(templateEnv, name)
}
