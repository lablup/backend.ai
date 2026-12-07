package writepos

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/store/postgres"
)

func (w *Recorder) RecordUser(ctx context.Context, db DB, user entity.UserID, lsn postgres.LSN) error {
	return w.upsertUserWritePosition(ctx, db, user, lsn)
}

func (w *Recorder) RecordPermission(ctx context.Context, db DB, lsn postgres.LSN) error {
	return w.updatePermissionWritePosition(ctx, db, lsn)
}

func (w *Recorder) Current(ctx context.Context, db DB) (postgres.LSN, error) {
	return w.currentWriteLSN(ctx, db)
}
