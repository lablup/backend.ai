// Package templatedb builds the template databases of tests from migration files. A template per
// set of migration files, per seed of Seeded and per rows of WithRows, is kept as `tmpl_*`; drop
// the stale ones with `DROP DATABASE`. A template of more than checkpointStep files is a copy of the template of the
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

	// builderVersion is part of the name of a template: raise it when the way a template is built
	// changes (how `migrate` applies the files, how WithRows empties the tables), so the templates
	// built before are not used.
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

// WithRows returns the template of the migration files of files that holds the rows of rows and no
// other: every table but the one of goose is emptied after the migrations, sequences of the columns
// restart, and rows runs. It is built once per content of the two.
func WithRows(files fs.FS, rows string) (testdb.Template, error) {
	if rows == "" {
		return testdb.Template{}, errors.New("rows is empty")
	}
	list, err := readMigrations(files)
	if err != nil {
		return testdb.Template{}, err
	}
	return templateDB{name: rowsTemplateName(list, rows), files: files, rows: rows}.template(), nil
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
// also has the files and the seed that come before them, and one of WithRows has the rows that
// replace those of the migrations.
type templateDB struct {
	name   string
	files  fs.FS
	before fs.FS
	seed   string
	rows   string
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
	if err := fillTemplate(ctx, admin.Config(), tmpl); err != nil {
		return err
	}
	if _, err := admin.Exec(ctx, "ALTER DATABASE "+quoted+" IS_TEMPLATE true"); err != nil {
		return fmt.Errorf("mark the template: %w", err)
	}
	return nil
}

// fillTemplate brings the database createTemplate made to the content of tmpl.
func fillTemplate(ctx context.Context, cfg *pgx.ConnConfig, tmpl templateDB) error {
	if tmpl.rows != "" {
		return replaceRows(ctx, cfg, tmpl.name, tmpl.rows)
	}
	if tmpl.before != nil {
		if err := runSeed(ctx, cfg, tmpl.name, tmpl.seed); err != nil {
			return err
		}
	}
	return applyMigrations(ctx, cfg, tmpl.name, tmpl.files)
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
// It is empty when there are no such files. A template of WithRows is a copy of the template of all
// its files.
func createTemplate(ctx context.Context, admin *pgx.Conn, tmpl templateDB) error {
	query := "CREATE DATABASE " + pgx.Identifier{tmpl.name}.Sanitize()
	base := tmpl.before
	switch {
	case tmpl.rows != "":
		base = tmpl.files
	case base == nil:
		files, err := readMigrations(tmpl.files)
		if err != nil {
			return err
		}
		base = checkpoint(files)
	}
	if base != nil {
		list, err := readMigrations(base)
		if err != nil {
			return err
		}
		from := templateDB{name: templateName(list), files: base}
		// The lock of the base is held until the copy is made: CREATE DATABASE fails while another
		// session copies it. The locks are always taken from a template of WithRows to that of its
		// files, and from more files to fewer.
		if err := testdb.Lock(ctx, admin, from.name); err != nil {
			return err
		}
		defer func() { _ = testdb.Unlock(admin, from.name) }()
		if err := ensureTemplate(ctx, admin, from); err != nil {
			return err
		}
		query += " TEMPLATE " + pgx.Identifier{from.name}.Sanitize()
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

// replaceRows empties every table of the database but the one of goose and runs rows on it, in one
// transaction. The tables are read from the catalog, so a new migration adds none to a list. One
// TRUNCATE takes all of them, which satisfies the foreign keys between them, and it restarts the
// sequences that columns own.
func replaceRows(ctx context.Context, cfg *pgx.ConnConfig, database, rows string) error {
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
	err = pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		var tables string
		// A partition is emptied with its table.
		err := tx.QueryRow(ctx, `SELECT string_agg(format('%I.%I', n.nspname, c.relname), ', ')
			FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
			WHERE c.relkind IN ('r', 'p') AND NOT c.relispartition
				AND n.nspname <> 'information_schema' AND NOT starts_with(n.nspname, 'pg_')
				AND (n.nspname, c.relname) <> ('public', 'goose_db_version')`).Scan(&tables)
		if err != nil {
			return fmt.Errorf("list the tables: %w", err)
		}
		if _, err := tx.Exec(ctx, "TRUNCATE "+tables+" RESTART IDENTITY"); err != nil {
			return fmt.Errorf("empty the tables: %w", err)
		}
		if _, err := tx.Exec(ctx, rows); err != nil {
			return fmt.Errorf("insert the rows: %w", err)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("replace the rows of the template: %w", err)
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

// rowsTemplateName changes with the files of the template and the rows.
func rowsTemplateName(files []file, rows string) string {
	h := sha256.New()
	h.Write([]byte(templateName(files)))
	h.Write([]byte{0})
	h.Write([]byte("rows"))
	h.Write([]byte{0})
	h.Write([]byte(rows))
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
