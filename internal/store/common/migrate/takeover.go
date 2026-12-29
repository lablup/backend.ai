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
// lock of the migrations, and runs before goose, which creates its table outside that lock.
func takeover(ctx context.Context, db *sql.DB, lockWait time.Duration) (retErr error) {
	locker, err := newLocker(lockWait)
	if err != nil {
		return err
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("connect to the database: %w", err)
	}
	defer func() { _ = conn.Close() }()
	if err := locker.SessionLock(ctx, conn); err != nil {
		return fmt.Errorf("lock the migrations: %w", err)
	}
	defer func() {
		retErr = errors.Join(retErr, locker.SessionUnlock(context.WithoutCancel(ctx), conn))
	}()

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
		current := "empty"
		if len(revisions) > 0 {
			current = strings.Join(revisions, ", ")
		}
		return fmt.Errorf("cannot take over the database: alembic_version is %s, but %s (Backend.AI %s) is required. "+
			"Upgrade the database to Backend.AI %s with the alembic of that release (`alembic upgrade head`, see migrations/docs/upgrade.md), "+
			"then run `manager migrate up` again. The database was not changed",
			current, takeoverRevision, takeoverRelease, takeoverRelease)
	}
	if err := recordInitial(ctx, conn, hasGooseTable); err != nil {
		return err
	}
	slog.InfoContext(ctx, "took over the alembic database: recorded 0001 as applied",
		slog.String("alembic_version", takeoverRevision))
	return nil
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
