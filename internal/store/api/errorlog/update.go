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

// Get reads an error log. The caller needs the READ of the owner user of the log, and a log with
// no owner is read by a superadmin or a monitor only; a log that
// does not exist and one the caller may not read are the same failure for a caller that is not
// a superadmin. A read records no audit entry.
func (s *Store) Get(ctx context.Context, id entity.ErrorLogID) (errorlog.ErrorLog, error) {
	return pipeline.Read(ctx, s.env, getRead{s: s, id: id})
}

type getRead struct {
	s  *Store
	id entity.ErrorLogID
}

func (getRead) Requirement() rbac.Requirement {
	return rbac.FieldOwnerRequirement{Op: errorlog.GetOperation()}
}

func (r getRead) FieldOwners(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	owners, err := r.s.ownersOf(ctx, tx, []entity.ErrorLogID{r.id}, errcode.Read)
	if err != nil {
		return nil, err
	}
	if owners[0] == (entity.RuntimeID{}) {
		// A log with no owner has no READ to ask: a superadmin and a monitor read it, as the
		// global search does, and the gate refuses any other caller on the zero owner.
		logs, err := r.s.logsIn(ctx, tx, []entity.ErrorLogID{r.id}, errcode.Read)
		if err != nil {
			return nil, err
		}
		if _, exists := logs[r.id]; !exists {
			return nil, errcode.NewEntity(errorlog.Type(), errcode.Read, errcode.NotFound)
		}
	}
	return owners, nil
}

func (getRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r getRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (errorlog.ErrorLog, error) {
	logs, err := r.s.logsIn(ctx, tx, []entity.ErrorLogID{r.id}, errcode.Read)
	if err != nil {
		return errorlog.ErrorLog{}, err
	}
	l, ok := logs[r.id]
	if !ok {
		return errorlog.ErrorLog{}, errcode.NewEntity(errorlog.Type(), errcode.Read, errcode.NotFound)
	}
	return l, nil
}

// Update sets is_cleared of an error log and returns the log. The gate is the UPDATE of the
// owner user of the log.
func (s *Store) Update(ctx context.Context, id entity.ErrorLogID, in errorlog.UpdateInput) (errorlog.ErrorLog, error) {
	return pipeline.Write(ctx, s.env, updateWrite{s: s, id: id, in: in})
}

type updateWrite struct {
	s  *Store
	id entity.ErrorLogID
	in errorlog.UpdateInput
}

func (updateWrite) Requirement() rbac.Requirement {
	return rbac.FieldOwnerRequirement{Op: errorlog.UpdateOperation()}
}

func (w updateWrite) FieldOwners(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	return w.s.ownerOf(ctx, tx, w.id, errcode.Update)
}

// AuditDetail names the log.
func (w updateWrite) AuditDetail() string { return "error log " + w.id.String() }

func (w updateWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (errorlog.ErrorLog, error) {
	return w.s.setCleared(ctx, tx, w.id, w.in)
}

// PartialBulkUpdate sets is_cleared of each error log of items. A log that fails is in Failed
// and does not undo the others. The gate is the UPDATE of the owner user of each log.
func (s *Store) PartialBulkUpdate(ctx context.Context, items []errorlog.BulkUpdateItem) (query.Partial[entity.ErrorLogID, errorlog.ErrorLog], error) {
	if err := errorlog.ValidateBulkUpdate(items); err != nil {
		return query.Partial[entity.ErrorLogID, errorlog.ErrorLog]{}, err
	}
	w := bulkUpdateWrite{s: s, items: make([]entity.ErrorLogID, len(items)), inputs: make(map[entity.ErrorLogID]errorlog.UpdateInput, len(items))}
	for i, it := range items {
		w.items[i] = it.ID
		w.inputs[it.ID] = it.Input
	}
	return pipeline.WriteBulk(ctx, s.env, w)
}

type bulkUpdateWrite struct {
	s      *Store
	items  []entity.ErrorLogID
	inputs map[entity.ErrorLogID]errorlog.UpdateInput
}

func (bulkUpdateWrite) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: errorlog.BulkUpdateOperation(), Kind: rbac.BulkFieldOwners}
}

func (w bulkUpdateWrite) Items() []entity.ErrorLogID { return w.items }

// Targets is not called: the owners are read by FieldOwners.
func (bulkUpdateWrite) Targets(entity.ErrorLogID) []entity.RuntimeID { return nil }

func (w bulkUpdateWrite) FieldOwners(ctx context.Context, tx pgx.Tx, ids []entity.ErrorLogID) ([]entity.RuntimeID, error) {
	return w.s.ownersOf(ctx, tx, ids, errcode.Update)
}

func (w bulkUpdateWrite) Write(ctx context.Context, tx pgx.Tx, id entity.ErrorLogID) (errorlog.ErrorLog, error) {
	return w.s.setCleared(ctx, tx, id, w.inputs[id])
}

func (s *Store) setCleared(ctx context.Context, tx pgx.Tx, id entity.ErrorLogID, in errorlog.UpdateInput) (errorlog.ErrorLog, error) {
	got, err := s.q.UpdateErrorLog(ctx, tx, sqlgen.UpdateErrorLogParams{ID: id.UUID(), IsCleared: in.IsCleared})
	if err != nil {
		return errorlog.ErrorLog{}, db.TranslateError(err, errorlog.Type(), errcode.Update)
	}
	return logOf(sqlgen.CreateErrorLogRow(got)), nil
}

// ownerOf is the owner of one log. A log that does not exist and a log with no owner are
// NotFound.
func (s *Store) ownerOf(ctx context.Context, tx pgx.Tx, id entity.ErrorLogID, op errcode.Operation) ([]entity.RuntimeID, error) {
	owners, err := s.ownersOf(ctx, tx, []entity.ErrorLogID{id}, op)
	if err != nil {
		return nil, err
	}
	if owners[0] == (entity.RuntimeID{}) {
		return nil, errcode.NewEntity(errorlog.Type(), op, errcode.NotFound)
	}
	return owners, nil
}

// ownersOf is the owner user of each log of ids, in order: the zero RuntimeID for a log that
// does not exist or has no owner.
func (s *Store) ownersOf(ctx context.Context, tx pgx.Tx, ids []entity.ErrorLogID, op errcode.Operation) ([]entity.RuntimeID, error) {
	logs, err := s.logsIn(ctx, tx, ids, op)
	if err != nil {
		return nil, err
	}
	out := make([]entity.RuntimeID, len(ids))
	for i, id := range ids {
		if l, ok := logs[id]; ok && l.UserID != nil {
			out[i] = l.UserID.Runtime()
		}
	}
	return out, nil
}

// logsIn reads the logs of ids that exist.
func (s *Store) logsIn(ctx context.Context, tx pgx.Tx, ids []entity.ErrorLogID, op errcode.Operation) (map[entity.ErrorLogID]errorlog.ErrorLog, error) {
	keys := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		keys[i] = id.UUID()
	}
	rows, err := s.q.ListErrorLogsByID(ctx, tx, keys)
	if err != nil {
		return nil, db.TranslateError(err, errorlog.Type(), op)
	}
	out := make(map[entity.ErrorLogID]errorlog.ErrorLog, len(rows))
	for _, row := range rows {
		l := logOf(sqlgen.CreateErrorLogRow(row))
		out[l.ID] = l
	}
	return out, nil
}
