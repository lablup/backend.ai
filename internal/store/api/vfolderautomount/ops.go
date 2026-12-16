package vfolderautomountstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/vfolderautomount"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/vfolderautomount/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Create makes an auto mount in a project or of a user, with its permission graph node. The
// gate is the CREATE of the auto mount type in the project or the user. The vfolder has to be
// ready and belong to the project, or to the personal project of the user.
func (s *Store) Create(ctx context.Context, in vfolderautomount.CreateInput) (vfolderautomount.AutoMount, error) {
	return pipeline.Write(ctx, s.std.Pipeline, createWrite{s: s, in: in})
}

// createWrite is the write of Create. The audit entry names the auto mount it made.
type createWrite struct {
	s  *Store
	in vfolderautomount.CreateInput
}

func (w createWrite) Requirement() rbac.Requirement {
	scope, err := w.in.Scope()
	if err != nil {
		return rbac.ScopeRequirement{Op: vfolderautomount.CreateOperation()}
	}
	return rbac.ScopeRequirement{Op: vfolderautomount.CreateOperation(), Scopes: []entity.RuntimeID{scope}}
}

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (vfolderautomount.AutoMount, error) {
	if err := w.in.Validate(); err != nil {
		return vfolderautomount.AutoMount{}, err
	}
	return row.Create(ctx, w.s.graph, tx, createSpec{q: w.s.q, in: w.in, history: w.s.history})
}

func (createWrite) AuditTargets(m vfolderautomount.AutoMount) []entity.RuntimeID {
	return []entity.RuntimeID{m.ID.Runtime()}
}

// PartialBulkCreate runs Create for each item, each in its own transaction, so each item is
// gated in its own scope. An item that fails is in Failed with its index and does not undo the
// others.
func (s *Store) PartialBulkCreate(ctx context.Context, items []vfolderautomount.CreateInput) (query.Partial[int, vfolderautomount.AutoMount], error) {
	if len(items) == 0 || len(items) > vfolderautomount.MaxBulkItems {
		return query.Partial[int, vfolderautomount.AutoMount]{}, errcode.NewEntity(vfolderautomount.Type(), errcode.Create, errcode.InvalidInput).
			WithMsg("a bulk create takes from 1 to 100 items")
	}
	var out query.Partial[int, vfolderautomount.AutoMount]
	for i, in := range items {
		created, err := s.Create(ctx, in)
		if err != nil {
			out.Failed = append(out.Failed, query.Failure[int]{ID: i, Err: err})
			continue
		}
		out.Successes = append(out.Successes, created)
	}
	return out, nil
}

// Get returns an auto mount whatever its state is, read from the primary.
func (s *Store) Get(ctx context.Context, id entity.VFolderAutoMountID) (vfolderautomount.AutoMount, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each auto mount of ids. One the acting user cannot read or that does not exist
// is in Failed and does not undo the others.
func (s *Store) BulkGet(ctx context.Context, ids []entity.VFolderAutoMountID) (query.Partial[entity.VFolderAutoMountID, vfolderautomount.AutoMount], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}

// Update changes the fields a user edits. A deleted auto mount is a conflict.
func (s *Store) Update(ctx context.Context, id entity.VFolderAutoMountID, in vfolderautomount.UpdateInput) (vfolderautomount.AutoMount, error) {
	return standard.Update(ctx, s.std, s.rows, vfolderautomount.UpdateItem{ID: id, Input: in})
}

// PartialBulkUpdate updates each auto mount of items. An item that fails is in Failed.
func (s *Store) PartialBulkUpdate(ctx context.Context, items []vfolderautomount.UpdateItem) (query.Partial[entity.VFolderAutoMountID, vfolderautomount.AutoMount], error) {
	return standard.PartialBulkUpdate(ctx, s.std, s.rows, items)
}

// move is a lifetime request.
type move int

const (
	moveSoftDelete move = iota
	moveRestore
	movePurge
)

// SoftDelete changes state to deleted. A deleted auto mount stays as it is.
func (s *Store) SoftDelete(ctx context.Context, id entity.VFolderAutoMountID) (vfolderautomount.AutoMount, error) {
	return pipeline.Write(ctx, s.std.Pipeline, moveWrite{s: s, id: id, move: moveSoftDelete})
}

// Restore changes state to ready. A ready auto mount stays as it is. A ready auto mount of the
// scope with the same vfolder or the same destination, and a vfolder that is not ready, are a
// conflict.
func (s *Store) Restore(ctx context.Context, id entity.VFolderAutoMountID) (vfolderautomount.AutoMount, error) {
	return pipeline.Write(ctx, s.std.Pipeline, moveWrite{s: s, id: id, move: moveRestore})
}

// Purge deletes a soft deleted auto mount with its node at once and returns it as it was. An
// auto mount that is not soft deleted is a conflict.
func (s *Store) Purge(ctx context.Context, id entity.VFolderAutoMountID) (vfolderautomount.AutoMount, error) {
	return pipeline.Write(ctx, s.std.Pipeline, moveWrite{s: s, id: id, move: movePurge})
}

// PartialBulkSoftDelete soft deletes each auto mount of ids.
func (s *Store) PartialBulkSoftDelete(ctx context.Context, ids []entity.VFolderAutoMountID) (query.Partial[entity.VFolderAutoMountID, vfolderautomount.AutoMount], error) {
	return s.bulkMove(ctx, ids, moveSoftDelete)
}

// PartialBulkRestore restores each auto mount of ids.
func (s *Store) PartialBulkRestore(ctx context.Context, ids []entity.VFolderAutoMountID) (query.Partial[entity.VFolderAutoMountID, vfolderautomount.AutoMount], error) {
	return s.bulkMove(ctx, ids, moveRestore)
}

// PartialBulkPurge purges each auto mount of ids.
func (s *Store) PartialBulkPurge(ctx context.Context, ids []entity.VFolderAutoMountID) (query.Partial[entity.VFolderAutoMountID, vfolderautomount.AutoMount], error) {
	return s.bulkMove(ctx, ids, movePurge)
}

func (s *Store) bulkMove(ctx context.Context, ids []entity.VFolderAutoMountID, m move) (query.Partial[entity.VFolderAutoMountID, vfolderautomount.AutoMount], error) {
	w := bulkMoveWrite{s: s, ids: ids, move: m}
	if err := vfolderautomount.ValidateBulkIDs(w.op().CodeOperation, ids); err != nil {
		return query.Partial[entity.VFolderAutoMountID, vfolderautomount.AutoMount]{}, err
	}
	return pipeline.WriteBulk(ctx, s.std.Pipeline, w)
}

// moveWrite is the write of one lifetime request.
type moveWrite struct {
	s    *Store
	id   entity.VFolderAutoMountID
	move move
}

func (w moveWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: singleOp(w.move), ID: w.id.Runtime()}
}

func (w moveWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (vfolderautomount.AutoMount, error) {
	return w.s.apply(ctx, tx, w.id, w.move)
}

// bulkMoveWrite is the write of a lifetime request on each auto mount of a list.
type bulkMoveWrite struct {
	s    *Store
	ids  []entity.VFolderAutoMountID
	move move
}

func (w bulkMoveWrite) op() rbac.Operation { return singleOp(w.move).Operation }

func (w bulkMoveWrite) Items() []entity.VFolderAutoMountID { return w.ids }

func (bulkMoveWrite) Targets(id entity.VFolderAutoMountID) []entity.RuntimeID {
	return []entity.RuntimeID{id.Runtime()}
}

func (w bulkMoveWrite) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: bulkOp(w.move), Kind: rbac.BulkEntities}
}

func (w bulkMoveWrite) Write(ctx context.Context, tx pgx.Tx, id entity.VFolderAutoMountID) (vfolderautomount.AutoMount, error) {
	return w.s.apply(ctx, tx, id, w.move)
}

func singleOp(m move) rbac.SingleOp {
	switch m {
	case moveRestore:
		return vfolderautomount.RestoreOperation()
	case movePurge:
		return vfolderautomount.PurgeOperation()
	case moveSoftDelete:
		return vfolderautomount.SoftDeleteOperation()
	}
	return vfolderautomount.SoftDeleteOperation()
}

func bulkOp(m move) rbac.BulkOp {
	switch m {
	case moveRestore:
		return vfolderautomount.PartialBulkRestoreOperation()
	case movePurge:
		return vfolderautomount.PartialBulkPurgeOperation()
	case moveSoftDelete:
		return vfolderautomount.PartialBulkSoftDeleteOperation()
	}
	return vfolderautomount.PartialBulkSoftDeleteOperation()
}

// apply runs one lifetime request in the transaction. The row lock serializes the requests of
// one auto mount. A request that finds the row as asked writes nothing and records nothing.
func (s *Store) apply(ctx context.Context, tx pgx.Tx, id entity.VFolderAutoMountID, m move) (vfolderautomount.AutoMount, error) {
	op := singleOp(m).CodeOperation
	locked, found, err := db.Optional(s.q.LockVFolderAutoMount(ctx, tx, id))
	if err != nil {
		return vfolderautomount.AutoMount{}, db.TranslateError(err, vfolderautomount.Type(), op)
	}
	if !found {
		return vfolderautomount.AutoMount{}, errcode.NewEntity(vfolderautomount.Type(), op, errcode.NotFound)
	}
	cur := toAutoMount(sqlgen.GetVFolderAutoMountRow(locked))
	switch m {
	case moveSoftDelete:
		return s.softDelete(ctx, tx, cur)
	case moveRestore:
		return s.restore(ctx, tx, cur)
	case movePurge:
		return s.purge(ctx, tx, cur)
	}
	return cur, nil
}

func (s *Store) softDelete(ctx context.Context, tx pgx.Tx, cur vfolderautomount.AutoMount) (vfolderautomount.AutoMount, error) {
	if cur.State == lifecycle.StateDeleted {
		return cur, nil
	}
	r, err := s.q.SoftDeleteVFolderAutoMount(ctx, tx, cur.ID)
	if err != nil {
		return vfolderautomount.AutoMount{}, db.TranslateError(err, vfolderautomount.Type(), errcode.SoftDelete)
	}
	return s.recorded(ctx, tx, toAutoMount(sqlgen.GetVFolderAutoMountRow(r)), lifecycle.StateReady)
}

func (s *Store) restore(ctx context.Context, tx pgx.Tx, cur vfolderautomount.AutoMount) (vfolderautomount.AutoMount, error) {
	if cur.State == lifecycle.StateReady {
		return cur, nil
	}
	r, found, err := db.Optional(s.q.RestoreVFolderAutoMount(ctx, tx, cur.ID))
	if err != nil {
		return vfolderautomount.AutoMount{}, db.TranslateError(err, vfolderautomount.Type(), errcode.Restore)
	}
	if !found {
		return vfolderautomount.AutoMount{}, vfolderautomount.ErrRestoreBlocked()
	}
	return s.recorded(ctx, tx, toAutoMount(sqlgen.GetVFolderAutoMountRow(r)), lifecycle.StateDeleted)
}

func (s *Store) purge(ctx context.Context, tx pgx.Tx, cur vfolderautomount.AutoMount) (vfolderautomount.AutoMount, error) {
	if cur.State != lifecycle.StateDeleted {
		return vfolderautomount.AutoMount{}, vfolderautomount.ErrPurgeNotDeleted()
	}
	deleted, err := row.Purge(ctx, s.graph, tx, purgeSpec{q: s.q, id: cur.ID})
	if err != nil {
		return vfolderautomount.AutoMount{}, err
	}
	if !deleted {
		return vfolderautomount.AutoMount{}, errcode.NewEntity(vfolderautomount.Type(), errcode.Purge, errcode.NotFound)
	}
	to := lifecycle.State(lifecycle.DesiredPurged)
	if err := s.history.RecordState(ctx, tx, history.StateChange{Target: cur.ID.Runtime(), From: lifecycle.StateDeleted, To: to}); err != nil {
		return vfolderautomount.AutoMount{}, err
	}
	return cur, nil
}

// recorded writes the transition record of a request that changed the row and returns the row.
func (s *Store) recorded(ctx context.Context, tx pgx.Tx, m vfolderautomount.AutoMount, from lifecycle.State) (vfolderautomount.AutoMount, error) {
	err := s.history.RecordState(ctx, tx, history.StateChange{Target: m.ID.Runtime(), From: from, To: m.State})
	return m, err
}
