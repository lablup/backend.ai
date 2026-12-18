// Package migrate applies the embedded SQL migrations (`migrations.Files`) with goose.
package migrate

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"path"
	"time"

	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"

	"github.com/lablup/backend.ai/migrations"
)

// versionTable is schema-qualified: 0001 sets an empty search_path on the session.
const versionTable = "public.goose_db_version"

// Migration is the state of one migration file.
type Migration struct {
	Version   int64
	Source    string
	Applied   bool
	AppliedAt time.Time
}

// Up applies the migrations that are not yet applied, in version order.
func Up(ctx context.Context, db *sql.DB) error {
	return up(ctx, db, migrations.Files)
}

// UpFS applies the migrations of fsys, as Up does those of the embedded files. It is for the tests
// of this package and for dbtest, which build a database from a set of the files.
func UpFS(ctx context.Context, db *sql.DB, fsys fs.FS) error {
	return up(ctx, db, fsys)
}

// UpApplied is Up that returns the file names it applied, in the order it applied them. It holds a
// session advisory lock of the database while it applies, so two runs at once apply in turn and
// the second applies what the first left.
func UpApplied(ctx context.Context, db *sql.DB) ([]string, error) {
	p, err := newProvider(db, migrations.Files)
	if err != nil {
		return nil, err
	}
	results, err := p.Up(ctx)
	if err != nil {
		return nil, fmt.Errorf("apply migrations: %w", err)
	}
	names := make([]string, len(results))
	for i, r := range results {
		names[i] = path.Base(r.Source.Path)
	}
	return names, nil
}

func up(ctx context.Context, db *sql.DB, fsys fs.FS) error {
	p, err := newProvider(db, fsys)
	if err != nil {
		return err
	}
	if _, err := p.Up(ctx); err != nil {
		return fmt.Errorf("apply migrations: %w", err)
	}
	return nil
}

// Status lists every migration file with whether it is applied.
func Status(ctx context.Context, db *sql.DB) ([]Migration, error) {
	p, err := newProvider(db, migrations.Files)
	if err != nil {
		return nil, err
	}
	statuses, err := p.Status(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the migration status: %w", err)
	}
	out := make([]Migration, 0, len(statuses))
	for _, s := range statuses {
		out = append(out, Migration{
			Version:   s.Source.Version,
			Source:    s.Source.Path,
			Applied:   s.State == goose.StateApplied,
			AppliedAt: s.AppliedAt,
		})
	}
	return out, nil
}

func newProvider(db *sql.DB, fsys fs.FS) (*goose.Provider, error) {
	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return nil, fmt.Errorf("create the migration lock: %w", err)
	}
	p, err := goose.NewProvider(goose.DialectPostgres, db, fsys, goose.WithTableName(versionTable), goose.WithSessionLocker(locker))
	if err != nil {
		return nil, fmt.Errorf("create the migration provider: %w", err)
	}
	return p, nil
}
