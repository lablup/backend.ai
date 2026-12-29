package migrate

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/pressly/goose/v3/database"
)

// takeoverRevision is the alembic head of takeoverRelease, the one revision of a database of main
// that is taken over (BEP-1107).
const (
	takeoverRevision = "c4f8a1d27e63"
	takeoverRelease  = "26.10.3"
)

// initialVersion is the version of 0001, the schema a database of main already has.
const initialVersion = 1

// takeover prepares a database that alembic made: with no applied version of goose and
// alembic_version at takeoverRevision, it records 0001 as applied; with any other alembic_version,
// it fails without a change. A database without alembic_version is left to goose. It holds the
// lock of the migrations, and runs before goose, which creates its table outside that lock. It
// returns the time it waited for the lock.
func takeover(ctx context.Context, db *sql.DB, lockWait time.Duration) (waited time.Duration, retErr error) {
	locker, err := newLocker(lockWait)
	if err != nil {
		return 0, err
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		return 0, fmt.Errorf("connect to the database: %w", err)
	}
	defer func() { _ = conn.Close() }()
	start := time.Now()
	if err := locker.SessionLock(ctx, conn); err != nil {
		return 0, fmt.Errorf("lock the migrations: %w", err)
	}
	waited = time.Since(start)
	defer func() {
		retErr = errors.Join(retErr, locker.SessionUnlock(context.WithoutCancel(ctx), conn))
	}()
	return waited, takeoverLocked(ctx, conn)
}

// remainingWait is what is left of lockWait after waited, which goose waits after takeover. Each
// wait ends on a try of the lock, so the two can exceed lockWait by the rounding to the period
// between two tries (`UpApplied`). A lockWait of zero is the default wait of goose. The result is
// never zero, which would be that default again.
func remainingWait(lockWait, waited time.Duration) time.Duration {
	if lockWait == 0 {
		lockWait = gooseLockWait
	}
	return max(lockWait-waited, time.Nanosecond)
}

// takeoverLocked is takeover on the connection that holds the lock.
func takeoverLocked(ctx context.Context, conn *sql.Conn) error {
	hasGooseTable, err := tableExists(ctx, conn, versionTable)
	if err != nil {
		return err
	}
	if hasGooseTable {
		var applied bool
		query := "SELECT EXISTS (SELECT 1 FROM " + versionTable + " WHERE version_id > 0)"
		if err := conn.QueryRowContext(ctx, query).Scan(&applied); err != nil {
			return fmt.Errorf("read the applied versions: %w", err)
		}
		if applied {
			return nil
		}
	}

	hasAlembicTable, err := tableExists(ctx, conn, "public.alembic_version")
	if err != nil || !hasAlembicTable {
		return err
	}
	revisions, err := alembicRevisions(ctx, conn)
	if err != nil {
		return err
	}
	if !slices.Equal(revisions, []string{takeoverRevision}) {
		return refusal(revisions)
	}
	if err := recordInitial(ctx, conn, hasGooseTable); err != nil {
		return err
	}
	slog.InfoContext(ctx, "took over the alembic database: recorded 0001 as applied",
		slog.String("alembic_version", takeoverRevision))
	return nil
}

// refusal is the error for an alembic_version that is not takeoverRevision: what it holds and what
// to do about it.
func refusal(revisions []string) error {
	var found, todo string
	switch len(revisions) {
	case 0:
		found = "has no row"
		todo = "Do not run `alembic upgrade head`, which would start from the first revision. " +
			"Find the revision the schema is at and record it again, or restore the database from a backup"
	case 1:
		found = "is " + revisions[0]
		todo = "Upgrade the database to Backend.AI " + takeoverRelease + " with the alembic of that release (`alembic upgrade head`)"
	default:
		found = "has the rows " + strings.Join(revisions, ", ")
		todo = "Run `alembic upgrade head` of Backend.AI " + takeoverRelease + ". " +
			"When it fails, find the revision the schema is at and correct the rows, or restore the database from a backup"
	}
	return fmt.Errorf("cannot take over the database: alembic_version %s, but %s (Backend.AI %s) is required. "+
		"%s, then run `manager migrate up` again (see migrations/docs/upgrade.md). The database was not changed",
		found, takeoverRevision, takeoverRelease, todo)
}

func tableExists(ctx context.Context, conn *sql.Conn, name string) (bool, error) {
	var exists bool
	if err := conn.QueryRowContext(ctx, "SELECT to_regclass($1) IS NOT NULL", name).Scan(&exists); err != nil {
		return false, fmt.Errorf("look up the table %s: %w", name, err)
	}
	return exists, nil
}

func alembicRevisions(ctx context.Context, conn *sql.Conn) ([]string, error) {
	rows, err := conn.QueryContext(ctx, "SELECT version_num FROM public.alembic_version ORDER BY version_num")
	if err != nil {
		return nil, fmt.Errorf("read alembic_version: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var revisions []string
	for rows.Next() {
		var revision string
		if err := rows.Scan(&revision); err != nil {
			return nil, fmt.Errorf("read alembic_version: %w", err)
		}
		revisions = append(revisions, revision)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read alembic_version: %w", err)
	}
	return revisions, nil
}

// recordInitial records 0001 in the goose table, which it creates when it does not exist, in one
// transaction.
func recordInitial(ctx context.Context, conn *sql.Conn, hasGooseTable bool) error {
	store, err := database.NewStore(database.DialectPostgres, versionTable)
	if err != nil {
		return fmt.Errorf("create the version store: %w", err)
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("record 0001: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if !hasGooseTable {
		if err := store.CreateVersionTable(ctx, tx); err != nil {
			return fmt.Errorf("create the version table: %w", err)
		}
		// goose requires the row of version 0.
		if err := store.Insert(ctx, tx, database.InsertRequest{Version: 0}); err != nil {
			return fmt.Errorf("record version 0: %w", err)
		}
	}
	if err := store.Insert(ctx, tx, database.InsertRequest{Version: initialVersion}); err != nil {
		return fmt.Errorf("record 0001: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("record 0001: %w", err)
	}
	return nil
}
