// Package testdb creates, copies, connects to and drops the PostgreSQL databases of tests. It does
// not know the migrations: a database is empty or a copy of a Template, which its caller describes
// and, when it does not exist, builds.
package testdb

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"maps"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	urlEnv  = "TEST_DATABASE_URL"
	ciEnv   = "CI"
	timeout = 30 * time.Second

	// templateTimeout bounds the wait for the lock of a template and its build, which a test of a
	// database that is created at the same time waits for. It is not the timeout of a test.
	templateTimeout = 10 * time.Minute

	readOnlySetting = "default_transaction_read_only"
)

// Template is the database a new one is copied from. The zero value is none: the new database has
// no tables.
type Template struct {
	Name string
	// Ensure builds the template when it does not exist. It is called with the lock of Name held,
	// on a connection to the server of TEST_DATABASE_URL. It is nil for a template that exists.
	Ensure func(ctx context.Context, admin *pgx.Conn) error
}

func (t Template) ensure(ctx context.Context, admin *pgx.Conn) error {
	if t.Ensure == nil {
		return nil
	}
	return t.Ensure(ctx, admin)
}

// build runs ensure under the lock of the template, so one process builds it and the others wait
// until it is complete. A complete template is not changed or dropped again: its name holds the
// hash of its content.
func (t Template) build(ctx context.Context, admin *pgx.Conn) error {
	if t.Ensure == nil {
		return nil
	}
	if err := Lock(ctx, admin, t.Name); err != nil {
		return err
	}
	defer func() { _ = Unlock(admin, t.Name) }()
	return t.Ensure(ctx, admin)
}

// New returns a pool on a new database copied from tmpl. The test is skipped under `-short` or
// without TEST_DATABASE_URL (a failure when CI is set). The pool is closed and the database
// dropped on test cleanup; it can be called from a t.Parallel test. configure changes the
// configuration of the pool before it opens.
func New(t *testing.T, tmpl Template, configure ...func(*pgxpool.Config)) *pgxpool.Pool {
	t.Helper()
	adminURL := AdminURL(t)

	createCtx, createCancel := context.WithTimeout(t.Context(), templateTimeout)
	defer createCancel()
	name, err := create(createCtx, adminURL, tmpl)
	if err != nil {
		t.Fatal(err)
	}
	quoted := pgx.Identifier{name}.Sanitize()
	t.Cleanup(func() {
		if err := drop(adminURL, quoted); err != nil {
			t.Errorf("drop database %s: %v", name, err)
		}
	})

	return connect(t, adminURL, name, configure...)
}

// ReadOnly returns a pool on the read-only database of tmpl (EnsureReadOnly), whose sessions
// default to read-only transactions. The test is skipped as with New. The pool is closed on test
// cleanup and the database is kept.
func ReadOnly(t *testing.T, tmpl Template) *pgxpool.Pool {
	t.Helper()
	adminURL := AdminURL(t)
	ctx, cancel := context.WithTimeout(t.Context(), templateTimeout)
	defer cancel()
	name, err := EnsureReadOnly(ctx, adminURL, tmpl)
	if err != nil {
		t.Fatal(err)
	}
	return Connect(t, adminURL, name, map[string]string{readOnlySetting: "on"})
}

// AdminURL returns TEST_DATABASE_URL. It skips the test under -short or without it.
func AdminURL(t *testing.T) string {
	t.Helper()
	if testing.Short() {
		t.Skip("skipped by -short")
	}
	adminURL := os.Getenv(urlEnv)
	if adminURL == "" {
		if os.Getenv(ciEnv) != "" {
			t.Fatalf("%s is not set while %s is set", urlEnv, ciEnv)
		}
		t.Skipf("%s is not set", urlEnv)
	}
	return adminURL
}

// URL returns the connection URL of the database of pool, which this package made.
func URL(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	u, err := url.Parse(os.Getenv(urlEnv))
	if err != nil {
		t.Fatalf("parse %s: %v", urlEnv, err)
	}
	u.Path = "/" + pool.Config().ConnConfig.Database
	return u.String()
}

// Connect returns a pool on the database name whose sessions start with params. It is closed on
// test cleanup.
func Connect(t *testing.T, adminURL, name string, params map[string]string) *pgxpool.Pool {
	t.Helper()
	return connect(t, adminURL, name, func(c *pgxpool.Config) { maps.Copy(c.ConnConfig.RuntimeParams, params) })
}

func connect(t *testing.T, adminURL, name string, configure ...func(*pgxpool.Config)) *pgxpool.Pool {
	t.Helper()
	poolCfg, err := pgxpool.ParseConfig(adminURL)
	if err != nil {
		t.Fatalf("parse %s: %v", urlEnv, err)
	}
	poolCfg.ConnConfig.Database = name
	for _, change := range configure {
		change(poolCfg)
	}
	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	defer cancel()
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		t.Fatalf("open pool: %v", err)
	}
	t.Cleanup(pool.Close)
	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("ping the test database: %v", err)
	}
	return pool
}

// create creates a random database copied from tmpl.
func create(ctx context.Context, adminURL string, tmpl Template) (string, error) {
	cfg, err := pgx.ParseConfig(adminURL)
	if err != nil {
		return "", fmt.Errorf("parse %s: %w", urlEnv, err)
	}
	name := "test_" + strings.ToLower(rand.Text())

	admin, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return "", fmt.Errorf("connect to %s: %w", urlEnv, err)
	}
	defer func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), timeout)
		defer closeCancel()
		_ = admin.Close(closeCtx)
	}()
	query := "CREATE DATABASE " + pgx.Identifier{name}.Sanitize()
	if tmpl.Name != "" {
		if err := tmpl.build(ctx, admin); err != nil {
			return "", err
		}
		// No lock for the copy: CREATE DATABASE takes a shared lock on its template, so copies of
		// one template run at the same time. It fails when a session stays connected to the
		// template, which only its build does.
		query += " TEMPLATE " + pgx.Identifier{tmpl.Name}.Sanitize()
	}
	if _, err := admin.Exec(ctx, query); err != nil {
		return "", fmt.Errorf("create database: %w", err)
	}
	return name, nil
}

// EnsureReadOnly returns the name of the read-only database of tmpl, which it copies from the
// template when it does not exist. The database is complete once its read-only setting is stored,
// which is the last step: one without it was left by a process that stopped, and is created again.
func EnsureReadOnly(ctx context.Context, adminURL string, tmpl Template) (string, error) {
	cfg, err := pgx.ParseConfig(adminURL)
	if err != nil {
		return "", fmt.Errorf("parse %s: %w", urlEnv, err)
	}
	name := "ro_" + strings.TrimPrefix(tmpl.Name, "tmpl_")

	admin, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return "", fmt.Errorf("connect to %s: %w", urlEnv, err)
	}
	defer func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), timeout)
		defer closeCancel()
		_ = admin.Close(closeCtx)
	}()
	ready, err := isReadOnly(ctx, admin, name)
	if err != nil || ready {
		return name, err
	}
	// The lock of the template, so one process creates the database. Closing admin releases it.
	if err := Lock(ctx, admin, tmpl.Name); err != nil {
		return "", err
	}
	ready, err = isReadOnly(ctx, admin, name)
	if err != nil || ready {
		return name, err
	}
	if err := tmpl.ensure(ctx, admin); err != nil {
		return "", err
	}
	quoted := pgx.Identifier{name}.Sanitize()
	if _, err := admin.Exec(ctx, "DROP DATABASE IF EXISTS "+quoted+" WITH (FORCE)"); err != nil {
		return "", fmt.Errorf("drop the unfinished read-only database: %w", err)
	}
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+quoted+" TEMPLATE "+pgx.Identifier{tmpl.Name}.Sanitize()); err != nil {
		return "", fmt.Errorf("create the read-only database: %w", err)
	}
	if _, err := admin.Exec(ctx, "ALTER DATABASE "+quoted+" SET "+readOnlySetting+" = on"); err != nil {
		return "", fmt.Errorf("make the database read-only: %w", err)
	}
	return name, nil
}

// isReadOnly reports whether the database name has the read-only setting.
func isReadOnly(ctx context.Context, admin *pgx.Conn, name string) (bool, error) {
	var ok bool
	err := admin.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_db_role_setting s
		JOIN pg_database d ON d.oid = s.setdatabase
		WHERE d.datname = $1 AND s.setrole = 0 AND $2 = ANY (s.setconfig))`, name, readOnlySetting+"=on").Scan(&ok)
	if err != nil {
		return false, fmt.Errorf("look up the read-only database: %w", err)
	}
	return ok, nil
}

// Lock takes the advisory lock of name, which is released by Unlock or by closing admin.
func Lock(ctx context.Context, admin *pgx.Conn, name string) error {
	if _, err := admin.Exec(ctx, "SELECT pg_advisory_lock($1)", lockKey(name)); err != nil {
		return fmt.Errorf("lock: %w", err)
	}
	return nil
}

// Unlock releases the advisory lock of name.
func Unlock(admin *pgx.Conn, name string) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	_, err := admin.Exec(ctx, "SELECT pg_advisory_unlock($1)", lockKey(name))
	return err
}

func drop(adminURL, quoted string) error {
	cfg, err := pgx.ParseConfig(adminURL)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return err
	}
	defer func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), timeout)
		defer closeCancel()
		_ = conn.Close(closeCtx)
	}()
	_, err = conn.Exec(ctx, "DROP DATABASE IF EXISTS "+quoted+" WITH (FORCE)")
	return err
}

// lockKey is the advisory lock key of a lock name.
func lockKey(name string) int64 {
	sum := sha256.Sum256([]byte(name))
	return int64(binary.BigEndian.Uint64(sum[:8]))
}
