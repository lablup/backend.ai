// Package migrate applies the embedded SQL migrations (`migrations.Files`) with goose. Before it
// applies them it takes over a database of main that alembic made (BEP-1107).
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

// Up applies the migrations that are not yet applied, in version order. On a database of main at
// the alembic head of 26.10 it records 0001 as applied first; on any other alembic_version it
// fails and changes nothing.
func Up(ctx context.Context, db *sql.DB) error {
	return up(ctx, db, migrations.Files)
}

// UpFS applies the migrations of fsys, as Up does those of the embedded files. It is for the tests
// of this package and for dbtest, which build a database from a set of the files.
func UpFS(ctx context.Context, db *sql.DB, fsys fs.FS) error {
	return up(ctx, db, fsys)
}

// UpResults is UpFS that returns the result of each file it applied, in the order it applied them,
// for a tool that times them. When a file fails, the error holds a *goose.PartialError with the
// files applied before it and the failed file.
func UpResults(ctx context.Context, db *sql.DB, fsys fs.FS) ([]*goose.MigrationResult, error) {
	waited, err := takeover(ctx, db, 0)
	if err != nil {
		return nil, err
	}
	p, err := newProvider(db, fsys, remainingWait(0, waited))
	if err != nil {
		return nil, err
	}
	results, err := p.Up(ctx)
	if err != nil {
		return nil, fmt.Errorf("apply migrations: %w", err)
	}
	return results, nil
}

// UpApplied is Up that returns the file names it applied, in the order it applied them. It holds a
// session advisory lock of the database while it applies, so two runs at once apply in turn and
// the second applies what the first left. The takeover and the apply each take the lock and share
// lockWait; a run fails when the lock is still held then. The lock is tried every 5 s, so the two
// waits can exceed lockWait by 5 s, and by less than 10 s when lockWait is not a multiple of 5 s. A lockWait of zero is the default wait of goose (5 minutes).
func UpApplied(ctx context.Context, db *sql.DB, lockWait time.Duration) ([]string, error) {
	waited, err := takeover(ctx, db, lockWait)
	if err != nil {
		return nil, err
	}
	p, err := newProvider(db, migrations.Files, remainingWait(lockWait, waited))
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
	_, err := UpResults(ctx, db, fsys)
	return err
}

// Status lists every migration file with whether it is applied.
func Status(ctx context.Context, db *sql.DB) ([]Migration, error) {
	p, err := newProvider(db, migrations.Files, 0)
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

// lockProbePeriod is the time between two tries of the lock, and gooseLockWait is the default wait
// of goose.
const (
	lockProbePeriod = 5 * time.Second
	gooseLockWait   = 5 * time.Minute
)

// newLocker returns the lock of the migrations.
func newLocker(lockWait time.Duration) (lock.SessionLocker, error) {
	if lockWait < 0 {
		return nil, fmt.Errorf("the lock wait must not be negative: %s", lockWait)
	}
	var lockOpts []lock.SessionLockerOption
	if lockWait > 0 {
		tries := uint64((lockWait + lockProbePeriod - 1) / lockProbePeriod)
		lockOpts = append(lockOpts, lock.WithLockTimeout(uint64(lockProbePeriod/time.Second), tries))
	}
	locker, err := lock.NewPostgresSessionLocker(lockOpts...)
	if err != nil {
		return nil, fmt.Errorf("create the migration lock: %w", err)
	}
	return locker, nil
}

func newProvider(db *sql.DB, fsys fs.FS, lockWait time.Duration) (*goose.Provider, error) {
	locker, err := newLocker(lockWait)
	if err != nil {
		return nil, err
	}
	p, err := goose.NewProvider(goose.DialectPostgres, db, fsys, goose.WithTableName(versionTable), goose.WithSessionLocker(locker))
	if err != nil {
		return nil, fmt.Errorf("create the migration provider: %w", err)
	}
	return p, nil
}
