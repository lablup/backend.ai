package writepos

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/store/postgres"
	sqlgen "github.com/lablup/backend.ai/internal/store/postgres/writepos/internal/sqlgen"
)

// DB is a pool or a transaction.
type DB = sqlgen.DBTX

// Recorder records the write positions. Build it once with New and share it.
type Recorder struct {
	q *sqlgen.Queries
}

// New returns a Recorder.
func New() *Recorder { return &Recorder{q: sqlgen.New()} }

// Written says which positions a committed write moves.
type Written struct {
	// User is the user whose position moves. The zero value moves none.
	User entity.UserID
	// Permission is true for a change of a role, a membership, a share or an ownership.
	Permission bool
}

// currentWriteLSN reads the write position of the primary. Call it on the primary after the
// commit: the position is not before the commit of the write.
func (w *Recorder) currentWriteLSN(ctx context.Context, db DB) (postgres.LSN, error) {
	text, err := w.q.CurrentWriteLSN(ctx, db)
	if err != nil {
		return 0, fmt.Errorf("read the write position: %w", err)
	}
	return postgres.ParseLSN(text)
}

// upsertUserWritePosition sets the position of user to lsn when lsn is greater than the stored one.
func (w *Recorder) upsertUserWritePosition(ctx context.Context, db DB, user entity.UserID, lsn postgres.LSN) error {
	_, err := w.q.UpsertUserWritePosition(ctx, db, sqlgen.UpsertUserWritePositionParams{UserID: user, Lsn: lsn.String()})
	if err != nil {
		return fmt.Errorf("record the write position of user %s: %w", user, err)
	}
	return nil
}

// updatePermissionWritePosition sets the permission position to lsn when lsn is greater than the
// stored one.
func (w *Recorder) updatePermissionWritePosition(ctx context.Context, db DB, lsn postgres.LSN) error {
	if _, err := w.q.UpdatePermissionWritePosition(ctx, db, lsn.String()); err != nil {
		return fmt.Errorf("record the permission write position: %w", err)
	}
	return nil
}

// Record records the positions a committed write moves, on the primary. A failure
// is logged and does not fail the request: a read then goes to the primary until the
// standby replays a later position, or until the lag limit passes.
func (w *Recorder) Record(ctx context.Context, db DB, written Written) {
	if written.User.IsZero() && !written.Permission {
		return
	}
	lsn, err := w.currentWriteLSN(ctx, db)
	if err != nil {
		slog.ErrorContext(ctx, "record the write position failed", "error", err)
		return
	}
	if !written.User.IsZero() {
		if err := w.upsertUserWritePosition(ctx, db, written.User, lsn); err != nil {
			slog.ErrorContext(ctx, "record the write position failed", "error", err)
		}
	}
	if written.Permission {
		if err := w.updatePermissionWritePosition(ctx, db, lsn); err != nil {
			slog.ErrorContext(ctx, "record the write position failed", "error", err)
		}
	}
}
