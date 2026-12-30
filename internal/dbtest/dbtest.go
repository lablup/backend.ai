// Package dbtest gives a test an isolated PostgreSQL database with the migrations applied.
// A template database per set of migration files, and per seed of NewSeeded, is kept as `tmpl_*`,
// and the database of ReadOnly per set of migration files as `ro_*`; drop the stale ones with
// `DROP DATABASE`. A template of more than checkpointStep files is a copy of the template of the
// files before its last checkpoint, so the files that two templates share are applied once.
package dbtest

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/store/common/migrate"
	"github.com/lablup/backend.ai/migrations"
)

const (
	urlEnv  = "TEST_DATABASE_URL"
	ciEnv   = "CI"
	timeout = 30 * time.Second

	// templateTimeout bounds the wait for the lock of a template and its build, which a test of a
	// database that is created at the same time waits for. It is not the timeout of a test.
	templateTimeout = 10 * time.Minute

	// builderVersion is part of the name of a template: raise it when the way the migrations are
	// applied (`migrate`) changes, so the templates built before are not used.
	builderVersion = 2

	// checkpointStep is the number of files between two templates that later templates start from.
	// A larger step applies more files per template, and a smaller one keeps more databases.
	checkpointStep = 10

	readOnlySetting = "default_transaction_read_only"
)

// emptyLockName is the lock of CREATE DATABASE without a template.
const emptyLockName = "empty"

// New returns a pool on a new database with the migrations applied. The test is skipped
// under `-short` or without TEST_DATABASE_URL (a failure when CI is set). The pool is
// closed and the database dropped on test cleanup; it can be called from a t.Parallel test.
func New(t *testing.T) *pgxpool.Pool {
	t.Helper()
	return open(t, source{files: migrations.Files})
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

// NewFrom is New with the migration files of files in place of the embedded ones: the database
// is copied from a template of those files, which is built once per content. The files are
// goose migrations in the root of files.
func NewFrom(t *testing.T, files fs.FS) *pgxpool.Pool {
	t.Helper()
	return open(t, source{files: files})
}

// NewSeeded is NewFrom for a database that starts from rows: the template applies the migrations of
// before, runs seed, then applies the migrations of through (which holds the files of before and
// the ones after them). The template is built once per content of the three. A seed that has a row
// of every table a later migration reads lets each test copy the database after those migrations
// instead of applying them again.
func NewSeeded(t *testing.T, before fs.FS, seed string, through fs.FS) *pgxpool.Pool {
	t.Helper()
	if err := checkSeeded(before, through); err != nil {
		t.Fatalf("dbtest.NewSeeded: %v", err)
	}
	return open(t, source{files: through, before: before, seed: seed})
}

// checkSeeded wants before to be set and every file of it to be in through with the same content, so
// the seed runs between files that through applies and does not change them.
func checkSeeded(before, through fs.FS) error {
	if before == nil {
		return errors.New("before is nil, so the seed would not run")
	}
	beforeFiles, err := readMigrations(before)
	if err != nil {
		return err
	}
	throughFiles, err := readMigrations(through)
	if err != nil {
		return err
	}
	for _, f := range beforeFiles {
		i := slices.IndexFunc(throughFiles, func(g file) bool { return g.name == f.name })
		if i < 0 || !bytes.Equal(throughFiles[i].sql, f.sql) {
			return fmt.Errorf("%s of before is not in through with the same content", f.name)
		}
	}
	return nil
}

// NewEmpty is New without the migrations: the database has no tables.
func NewEmpty(t *testing.T) *pgxpool.Pool {
	t.Helper()
	return open(t, source{})
}

// URL returns the connection URL of the database of pool, which New, NewEmpty or ReadOnly returned.
func URL(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	u, err := url.Parse(os.Getenv(urlEnv))
	if err != nil {
		t.Fatalf("parse %s: %v", urlEnv, err)
	}
	u.Path = "/" + pool.Config().ConnConfig.Database
	return u.String()
}

// source is where a new database comes from: the migration files of its template, or none for an empty one.
type source struct {
	files fs.FS
	// before and seed are the files applied first and the statements run after them, for NewSeeded.
	before fs.FS
	seed   string
}

// ReadOnly returns a pool on the database with the migrations applied that the tests of every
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
	adminURL := requireAdminURL(t)
	ctx, cancel := context.WithTimeout(t.Context(), templateTimeout)
	defer cancel()
	name, err := ensureReadOnly(ctx, adminURL, migrations.Files)
	if err != nil {
		t.Fatal(err)
	}
	return connect(t, adminURL, name, map[string]string{readOnlySetting: "on"})
}

// requireAdminURL skips the test under -short or without TEST_DATABASE_URL.
func requireAdminURL(t *testing.T) string {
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

func open(t *testing.T, src source) *pgxpool.Pool {
	t.Helper()
	adminURL := requireAdminURL(t)

	createCtx, createCancel := context.WithTimeout(t.Context(), templateTimeout)
	defer createCancel()
	name, err := createDatabase(createCtx, adminURL, src)
	if err != nil {
		t.Fatal(err)
	}
	quoted := pgx.Identifier{name}.Sanitize()
	t.Cleanup(func() {
		if err := dropDatabase(adminURL, quoted); err != nil {
			t.Errorf("drop database %s: %v", name, err)
		}
	})

	return connect(t, adminURL, name, nil)
}

// connect returns a pool on the database name whose sessions start with params. It is closed on
// test cleanup.
func connect(t *testing.T, adminURL, name string, params map[string]string) *pgxpool.Pool {
	t.Helper()
	poolCfg, err := pgxpool.ParseConfig(adminURL)
	if err != nil {
		t.Fatalf("parse %s: %v", urlEnv, err)
	}
	poolCfg.ConnConfig.Database = name
	maps.Copy(poolCfg.ConnConfig.RuntimeParams, params)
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

// createDatabase creates a random database from the template of the files of src, or an empty one.
func createDatabase(ctx context.Context, adminURL string, src source) (string, error) {
	cfg, err := pgx.ParseConfig(adminURL)
	if err != nil {
		return "", fmt.Errorf("parse %s: %w", urlEnv, err)
	}
	name := "test_" + strings.ToLower(rand.Text())

	var tmpl templateDB
	lockName := emptyLockName
	if src.files != nil {
		files, err := readMigrations(src.files)
		if err != nil {
			return "", err
		}
		tmpl = templateDB{name: templateName(files), files: src.files}
		if src.before != nil {
			beforeFiles, err := readMigrations(src.before)
			if err != nil {
				return "", err
			}
			tmpl = templateDB{name: seededTemplateName(files, beforeFiles, src.seed), files: src.files, before: src.before, seed: src.seed}
		}
		lockName = tmpl.name
	}

	admin, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return "", fmt.Errorf("connect to %s: %w", urlEnv, err)
	}
	defer func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), timeout)
		defer closeCancel()
		_ = admin.Close(closeCtx)
	}()
	// The lock serializes the build of a template and CREATE DATABASE from it, which fails while
	// another session copies the same template. One lock per template.
	if _, err := admin.Exec(ctx, "SELECT pg_advisory_lock($1)", lockKey(lockName)); err != nil {
		return "", fmt.Errorf("lock: %w", err)
	}
	query := "CREATE DATABASE " + pgx.Identifier{name}.Sanitize()
	if src.files != nil {
		if err := ensureTemplate(ctx, admin, cfg, tmpl); err != nil {
			return "", err
		}
		query += " TEMPLATE " + pgx.Identifier{tmpl.name}.Sanitize()
	}
	if _, err := admin.Exec(ctx, query); err != nil {
		return "", fmt.Errorf("create database: %w", err)
	}
	return name, nil
}

// ensureReadOnly returns the name of the read-only database of files, which it creates from their
// template when it does not exist. The database is complete once its read-only setting is stored,
// which is the last step: one without it was left by a process that stopped, and is created again.
func ensureReadOnly(ctx context.Context, adminURL string, files fs.FS) (string, error) {
	cfg, err := pgx.ParseConfig(adminURL)
	if err != nil {
		return "", fmt.Errorf("parse %s: %w", urlEnv, err)
	}
	list, err := readMigrations(files)
	if err != nil {
		return "", err
	}
	tmpl := templateDB{name: templateName(list), files: files}
	name := "ro_" + strings.TrimPrefix(tmpl.name, "tmpl_")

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
	// The lock of the template, as CREATE DATABASE copies it. Closing admin releases it.
	if _, err := admin.Exec(ctx, "SELECT pg_advisory_lock($1)", lockKey(tmpl.name)); err != nil {
		return "", fmt.Errorf("lock: %w", err)
	}
	ready, err = isReadOnly(ctx, admin, name)
	if err != nil || ready {
		return name, err
	}
	if err := ensureTemplate(ctx, admin, cfg, tmpl); err != nil {
		return "", err
	}
	quoted := pgx.Identifier{name}.Sanitize()
	if _, err := admin.Exec(ctx, "DROP DATABASE IF EXISTS "+quoted+" WITH (FORCE)"); err != nil {
		return "", fmt.Errorf("drop the unfinished read-only database: %w", err)
	}
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+quoted+" TEMPLATE "+pgx.Identifier{tmpl.name}.Sanitize()); err != nil {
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

// templateDB is a template database and the migration files it is built from. A seeded template
// also has the files and the seed that come before them.
type templateDB struct {
	name   string
	files  fs.FS
	before fs.FS
	seed   string
}

// ensureTemplate builds the template database when it does not exist. The caller holds the lock.
func ensureTemplate(ctx context.Context, admin *pgx.Conn, cfg *pgx.ConnConfig, tmpl templateDB) error {
	var isTemplate bool
	err := admin.QueryRow(ctx, "SELECT datistemplate FROM pg_database WHERE datname = $1", tmpl.name).Scan(&isTemplate)
	if err == nil && isTemplate {
		return nil
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("look up the template: %w", err)
	}
	quoted := pgx.Identifier{tmpl.name}.Sanitize()
	if err == nil {
		// A previous run stopped before it marked the database as a template.
		if _, err := admin.Exec(ctx, "DROP DATABASE "+quoted+" WITH (FORCE)"); err != nil {
			return fmt.Errorf("drop the unfinished template: %w", err)
		}
	}
	if err := createTemplate(ctx, admin, cfg, tmpl); err != nil {
		return err
	}
	if tmpl.before != nil {
		if err := runSeed(ctx, cfg, tmpl.name, tmpl.seed); err != nil {
			return err
		}
	}
	if err := applyMigrations(ctx, cfg, tmpl.name, tmpl.files); err != nil {
		return err
	}
	if _, err := admin.Exec(ctx, "ALTER DATABASE "+quoted+" IS_TEMPLATE true"); err != nil {
		return fmt.Errorf("mark the template: %w", err)
	}
	return nil
}

// applyMigrations uses its own connection: the dump sets an empty search_path on the session.
func applyMigrations(ctx context.Context, cfg *pgx.ConnConfig, database string, files fs.FS) error {
	cfg = cfg.Copy()
	cfg.Database = database
	db := migrate.Open(cfg)
	defer func() { _ = db.Close() }()
	if err := migrate.UpFS(ctx, db, files); err != nil {
		return fmt.Errorf("migrate the template: %w", err)
	}
	return nil
}

// createTemplate creates the database a template is built in: a copy of the template of the files
// before its seed or, without a seed, of the files before its last checkpoint, which is built once.
// It is empty when there are no such files.
func createTemplate(ctx context.Context, admin *pgx.Conn, cfg *pgx.ConnConfig, tmpl templateDB) error {
	query := "CREATE DATABASE " + pgx.Identifier{tmpl.name}.Sanitize()
	base := tmpl.before
	if base == nil {
		files, err := readMigrations(tmpl.files)
		if err != nil {
			return err
		}
		base = checkpoint(files)
	}
	if base != nil {
		name, err := ensureBase(ctx, admin, cfg, base)
		if err != nil {
			return err
		}
		defer func() { _ = unlock(admin, name) }()
		query += " TEMPLATE " + pgx.Identifier{name}.Sanitize()
	}
	if _, err := admin.Exec(ctx, query); err != nil {
		return fmt.Errorf("create the template: %w", err)
	}
	return nil
}

// checkpoint returns the files before the last checkpoint of files, a prefix whose length is a
// multiple of checkpointStep and less than that of files, or nil when there is none.
func checkpoint(files []file) fs.FS {
	n := (len(files) - 1) / checkpointStep * checkpointStep
	if n <= 0 {
		return nil
	}
	prefix := fstest.MapFS{}
	for _, f := range files[:n] {
		prefix[f.name] = &fstest.MapFile{Data: f.sql}
	}
	return prefix
}

// ensureBase builds the template that another one is copied from when it does not exist, and returns
// its name with its lock held: CREATE DATABASE fails while another session copies it. The files of
// the base are fewer than those of the copy, so the locks are always taken from more files to fewer.
func ensureBase(ctx context.Context, admin *pgx.Conn, cfg *pgx.ConnConfig, files fs.FS) (string, error) {
	list, err := readMigrations(files)
	if err != nil {
		return "", err
	}
	base := templateDB{name: templateName(list), files: files}
	if _, err := admin.Exec(ctx, "SELECT pg_advisory_lock($1)", lockKey(base.name)); err != nil {
		return "", fmt.Errorf("lock: %w", err)
	}
	if err := ensureTemplate(ctx, admin, cfg, base); err != nil {
		_ = unlock(admin, base.name)
		return "", err
	}
	return base.name, nil
}

func unlock(admin *pgx.Conn, name string) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	_, err := admin.Exec(ctx, "SELECT pg_advisory_unlock($1)", lockKey(name))
	return err
}

// runSeed runs the statements of seed on the database.
func runSeed(ctx context.Context, cfg *pgx.ConnConfig, database, seed string) error {
	cfg = cfg.Copy()
	cfg.Database = database
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return fmt.Errorf("connect to the template: %w", err)
	}
	defer func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), timeout)
		defer closeCancel()
		_ = conn.Close(closeCtx)
	}()
	if _, err := conn.Exec(ctx, seed); err != nil {
		return fmt.Errorf("seed the template: %w", err)
	}
	return nil
}

func dropDatabase(adminURL, quoted string) error {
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

type file struct {
	name string
	sql  []byte
}

func readMigrations(fsys fs.FS) ([]file, error) {
	names, err := fs.Glob(fsys, "*.sql")
	if err != nil {
		return nil, fmt.Errorf("list migrations: %w", err)
	}
	slices.Sort(names)
	files := make([]file, 0, len(names))
	for _, name := range names {
		sql, err := fs.ReadFile(fsys, name)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", name, err)
		}
		files = append(files, file{name: name, sql: sql})
	}
	return files, nil
}

// lockKey is the advisory lock key of a lock name.
func lockKey(name string) int64 {
	sum := sha256.Sum256([]byte(name))
	return int64(binary.BigEndian.Uint64(sum[:8]))
}

// templateName changes with the names and contents of the migration files and with builderVersion.
func templateName(files []file) string {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "builder %d", builderVersion)
	h.Write([]byte{0})
	for _, f := range files {
		h.Write([]byte(f.name))
		h.Write([]byte{0})
		h.Write(f.sql)
		h.Write([]byte{0})
	}
	return "tmpl_" + hex.EncodeToString(h.Sum(nil))[:16]
}

// seededTemplateName changes with the files of the template, the files applied before the seed and the seed.
func seededTemplateName(files, before []file, seed string) string {
	h := sha256.New()
	h.Write([]byte(templateName(files)))
	h.Write([]byte{0})
	for _, f := range before {
		h.Write([]byte(f.name))
		h.Write([]byte{0})
		h.Write(f.sql)
		h.Write([]byte{0})
	}
	h.Write([]byte(seed))
	return "tmpl_" + hex.EncodeToString(h.Sum(nil))[:16]
}
