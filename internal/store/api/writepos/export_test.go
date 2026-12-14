package writepos

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

func (w *Recorder) RecordUser(ctx context.Context, conn DB, user entity.UserID, lsn db.LSN) error {
	return w.recordUser(ctx, conn, user, lsn)
}

func (w *Recorder) RecordPermission(ctx context.Context, conn DB, lsn db.LSN) error {
	return w.recordPermission(ctx, conn, lsn)
}

func (w *Recorder) Current(ctx context.Context, conn DB) (db.LSN, error) {
	return w.current(ctx, conn)
}
