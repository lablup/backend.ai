package errorlogstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/errorlog"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/errorlog/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// BulkGet reads error logs by id, one answer per id. The caller needs the READ of the owner
// user of each log; a log that does not exist and one the caller may not read are the same
// failure for a caller that is not a superadmin. A read records no audit entry.
func (s *Store) BulkGet(ctx context.Context, ids []entity.ErrorLogID) (query.Partial[entity.ErrorLogID, errorlog.ErrorLog], error) {
	return pipeline.ReadBulk(ctx, s.env, &logsByID{s: s, ids: ids})
}

// logsByID is the bulk read of BulkGet.
type logsByID struct {
	s    *Store
	ids  []entity.ErrorLogID
	logs map[entity.ErrorLogID]errorlog.ErrorLog
}

func (*logsByID) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: errorlog.BulkGetOperation(), Kind: rbac.BulkFieldOwners}
}

func (*logsByID) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r *logsByID) Items() []entity.ErrorLogID { return r.ids }

func (*logsByID) Targets(entity.ErrorLogID) []entity.RuntimeID { return nil }

// FieldOwners reads the logs of all items in one query and returns the owner user of each.
func (r *logsByID) FieldOwners(ctx context.Context, tx pgx.Tx, items []entity.ErrorLogID) ([]entity.RuntimeID, error) {
	if err := r.load(ctx, tx, items); err != nil {
		return nil, err
	}
	out := make([]entity.RuntimeID, len(items))
	for i, id := range items {
		if l, ok := r.logs[id]; ok && l.UserID != nil {
			out[i] = l.UserID.Runtime()
		}
	}
	return out, nil
}

func (r *logsByID) load(ctx context.Context, tx pgx.Tx, ids []entity.ErrorLogID) error {
	keys := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		keys[i] = id.UUID()
	}
	rows, err := r.s.q.ListErrorLogsByID(ctx, tx, keys)
	if err != nil {
		return db.TranslateError(err, errorlog.Type(), errcode.Read)
	}
	r.logs = make(map[entity.ErrorLogID]errorlog.ErrorLog, len(rows))
	for _, row := range rows {
		l := logOf(sqlgen.CreateErrorLogRow(row))
		r.logs[l.ID] = l
	}
	return nil
}

func (r *logsByID) Read(ctx context.Context, tx pgx.Tx, id entity.ErrorLogID) (errorlog.ErrorLog, error) {
	if r.logs == nil {
		if err := r.load(ctx, tx, []entity.ErrorLogID{id}); err != nil {
			return errorlog.ErrorLog{}, err
		}
	}
	l, ok := r.logs[id]
	if !ok {
		return errorlog.ErrorLog{}, errcode.NewEntity(errorlog.Type(), errcode.Read, errcode.NotFound)
	}
	return l, nil
}
