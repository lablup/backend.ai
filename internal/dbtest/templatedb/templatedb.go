// Package templatedb builds the template databases of tests from migration files. A template per
// set of migration files, and per seed of Seeded, is kept as `tmpl_*`; drop the stale ones with
// `DROP DATABASE`. A template of more than checkpointStep files is a copy of the template of the
// files before its last checkpoint, so the files that two templates share are applied once.
package templatedb

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest/testdb"
	"github.com/lablup/backend.ai/internal/store/common/migrate"
)

const (
	timeout = 30 * time.Second

	// builderVersion is part of the name of a template: raise it when the way the migrations are
	// applied (`migrate`) changes, so the templates built before are not used.
	builderVersion = 2

	// checkpointStep is the number of files between two templates that later templates start from.
	// A larger step applies more files per template, and a smaller one keeps more databases.
	checkpointStep = 10
)

// Of returns the template of the migration files of files, goose migrations in the root of files.
// It is built once per content.
func Of(files fs.FS) (testdb.Template, error) {
	list, err := readMigrations(files)
	if err != nil {
		return testdb.Template{}, err
	}
	return templateDB{name: templateName(list), files: files}.template(), nil
}

// Seeded returns the template that applies the migrations of before, runs seed, then applies the
// migrations of through (which holds the files of before and the ones after them). It is built once
// per content of the three.
func Seeded(before fs.FS, seed string, through fs.FS) (testdb.Template, error) {
	if err := checkSeeded(before, through); err != nil {
		return testdb.Template{}, err
	}
	files, err := readMigrations(through)
	if err != nil {
		return testdb.Template{}, err
	}
	beforeFiles, err := readMigrations(before)
	if err != nil {
		return testdb.Template{}, err
	}
	name := seededTemplateName(files, beforeFiles, seed)
	return templateDB{name: name, files: through, before: before, seed: seed}.template(), nil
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

// templateDB is a template database and the migration files it is built from. A seeded template
// also has the files and the seed that come before them.
type templateDB struct {
	name   string
	files  fs.FS
	before fs.FS
	seed   string
}

func (tmpl templateDB) template() testdb.Template {
	return testdb.Template{Name: tmpl.name, Ensure: func(ctx context.Context, admin *pgx.Conn) error {
		return ensureTemplate(ctx, admin, tmpl)
	}}
}

// ensureTemplate builds the template database when it does not exist. The caller holds the lock.
func ensureTemplate(ctx context.Context, admin *pgx.Conn, tmpl templateDB) error {
	// NULL when there is no database of the name.
	var isTemplate *bool
	err := admin.QueryRow(ctx, "SELECT bool_and(datistemplate) FROM pg_database WHERE datname = $1", tmpl.name).Scan(&isTemplate)
	if err != nil {
		return fmt.Errorf("look up the template: %w", err)
	}
	if isTemplate != nil && *isTemplate {
		return nil
	}
	quoted := pgx.Identifier{tmpl.name}.Sanitize()
	if isTemplate != nil {
		// A previous run stopped before it marked the database as a template.
		if _, err := admin.Exec(ctx, "DROP DATABASE "+quoted+" WITH (FORCE)"); err != nil {
			return fmt.Errorf("drop the unfinished template: %w", err)
		}
	}
	if err := createTemplate(ctx, admin, tmpl); err != nil {
		return err
	}
	if tmpl.before != nil {
		if err := runSeed(ctx, admin.Config(), tmpl.name, tmpl.seed); err != nil {
			return err
		}
	}
	if err := applyMigrations(ctx, admin.Config(), tmpl.name, tmpl.files); err != nil {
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
func createTemplate(ctx context.Context, admin *pgx.Conn, tmpl templateDB) error {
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
		name, err := ensureBase(ctx, admin, base)
		if err != nil {
			return err
		}
		defer func() { _ = testdb.Unlock(admin, name) }()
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
func ensureBase(ctx context.Context, admin *pgx.Conn, files fs.FS) (string, error) {
	list, err := readMigrations(files)
	if err != nil {
		return "", err
	}
	base := templateDB{name: templateName(list), files: files}
	if err := testdb.Lock(ctx, admin, base.name); err != nil {
		return "", err
	}
	if err := ensureTemplate(ctx, admin, base); err != nil {
		_ = testdb.Unlock(admin, base.name)
		return "", err
	}
	return base.name, nil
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
