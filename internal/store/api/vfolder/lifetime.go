package vfolderstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/vfolder/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// move is a lifetime request.
type move int

const (
	moveSoftDelete move = iota
	moveRestore
	movePurge
)

// request is one lifetime request: the move and the options of a purge.
type request struct {
	move  move
	purge vfolder.PurgeOptions
}

// SoftDelete changes state to deleted and records the state it started from. A deleted vfolder
// stays as it is. A vfolder that is creating or purging, one a session that is not finished
// or a replica without a session that has not ended mounts, and the source of a clone in progress are a conflict.
func (s *Store) SoftDelete(ctx context.Context, id entity.VFolderID) (vfolder.VFolder, error) {
	return pipeline.Write(ctx, s.std.Pipeline, &moveWrite{s: s, id: id, req: request{move: moveSoftDelete}})
}

// Restore changes state back to the one the soft delete started from, ready when none is
// recorded. A vfolder that is not deleted stays as it is. A vfolder whose purge is requested
// or whose project is not ready is a conflict.
func (s *Store) Restore(ctx context.Context, id entity.VFolderID) (vfolder.VFolder, error) {
	return pipeline.Write(ctx, s.std.Pipeline, &moveWrite{s: s, id: id, req: request{move: moveRestore}})
}

// Purge requests the permanent deletion of a soft deleted vfolder: desired_state becomes
// purged, and the worker deletes the row. An active deployment that uses the vfolder, and a
// model card that names it, are a conflict unless the options say otherwise. Repeating the
// request returns the same vfolder, with force added when the options ask for it. The wake-up
// is sent after a request that changed the row, not after a repeat.
func (s *Store) Purge(ctx context.Context, id entity.VFolderID, opts vfolder.PurgeOptions) (vfolder.VFolder, error) {
	w := &moveWrite{s: s, id: id, req: request{move: movePurge, purge: opts}}
	v, err := pipeline.Write(ctx, s.std.Pipeline, w)
	if err != nil {
		return vfolder.VFolder{}, err
	}
	if w.changed {
		s.std.Wakeup.Notify(vfolder.Type())
	}
	return v, nil
}

// PartialBulkSoftDelete soft deletes each vfolder of ids.
func (s *Store) PartialBulkSoftDelete(ctx context.Context, ids []entity.VFolderID) (query.Partial[entity.VFolderID, vfolder.VFolder], error) {
	return s.bulkMove(ctx, ids, request{move: moveSoftDelete})
}

// PartialBulkRestore restores each vfolder of ids.
func (s *Store) PartialBulkRestore(ctx context.Context, ids []entity.VFolderID) (query.Partial[entity.VFolderID, vfolder.VFolder], error) {
	return s.bulkMove(ctx, ids, request{move: moveRestore})
}

// PartialBulkPurge requests the purge of each vfolder of ids with the same options. The wake-up
// is sent once, after a request that changed a row.
func (s *Store) PartialBulkPurge(ctx context.Context, ids []entity.VFolderID, opts vfolder.PurgeOptions) (query.Partial[entity.VFolderID, vfolder.VFolder], error) {
	w := &bulkMoveWrite{s: s, ids: ids, req: request{move: movePurge, purge: opts}}
	res, err := s.runBulkMove(ctx, w)
	if err == nil && w.changed {
		s.std.Wakeup.Notify(vfolder.Type())
	}
	return res, err
}

func (s *Store) bulkMove(ctx context.Context, ids []entity.VFolderID, req request) (query.Partial[entity.VFolderID, vfolder.VFolder], error) {
	return s.runBulkMove(ctx, &bulkMoveWrite{s: s, ids: ids, req: req})
}

func (s *Store) runBulkMove(ctx context.Context, w *bulkMoveWrite) (query.Partial[entity.VFolderID, vfolder.VFolder], error) {
	if err := vfolder.ValidateBulkIDs(w.op().CodeOperation, w.ids); err != nil {
		return query.Partial[entity.VFolderID, vfolder.VFolder]{}, err
	}
	return pipeline.WriteBulk(ctx, s.std.Pipeline, w)
}

// moveWrite is the write of one lifetime request. changed is set when the request changed the
// row.
type moveWrite struct {
	s       *Store
	id      entity.VFolderID
	req     request
	changed bool
}

func (w *moveWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: singleOp(w.req.move), ID: w.id.Runtime()}
}

func (w *moveWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (vfolder.VFolder, error) {
	v, changed, err := w.s.apply(ctx, tx, w.id, w.req)
	w.changed = changed
	return v, err
}

// bulkMoveWrite is the write of a lifetime request on each vfolder of a list. changed is set
// when a request changed a row.
type bulkMoveWrite struct {
	s       *Store
	ids     []entity.VFolderID
	req     request
	changed bool
}

func (w *bulkMoveWrite) op() rbac.Operation { return singleOp(w.req.move).Operation }

func (w *bulkMoveWrite) Items() []entity.VFolderID { return w.ids }

func (*bulkMoveWrite) Targets(id entity.VFolderID) []entity.RuntimeID {
	return []entity.RuntimeID{id.Runtime()}
}

func (w *bulkMoveWrite) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: bulkOp(w.req.move), Kind: rbac.BulkEntities}
}

func (w *bulkMoveWrite) Write(ctx context.Context, tx pgx.Tx, id entity.VFolderID) (vfolder.VFolder, error) {
	v, changed, err := w.s.apply(ctx, tx, id, w.req)
	if err == nil && changed {
		w.changed = true
	}
	return v, err
}

func singleOp(m move) rbac.SingleOp {
	switch m {
	case moveRestore:
		return vfolder.RestoreOperation()
	case movePurge:
		return vfolder.PurgeOperation()
	case moveSoftDelete:
		return vfolder.SoftDeleteOperation()
	}
	return vfolder.SoftDeleteOperation()
}

func bulkOp(m move) rbac.BulkOp {
	switch m {
	case moveRestore:
		return vfolder.PartialBulkRestoreOperation()
	case movePurge:
		return vfolder.PartialBulkPurgeOperation()
	case moveSoftDelete:
		return vfolder.PartialBulkSoftDeleteOperation()
	}
	return vfolder.PartialBulkSoftDeleteOperation()
}

// apply runs one lifetime request in the transaction. The row lock serializes the requests of
// one vfolder. A request that finds the row as asked writes nothing and records nothing; the
// bool is whether the request changed the state, the desired state or the force of the row.
func (s *Store) apply(ctx context.Context, tx pgx.Tx, id entity.VFolderID, req request) (vfolder.VFolder, bool, error) {
	op := singleOp(req.move).CodeOperation
	locked, found, err := db.Optional(s.q.LockVFolder(ctx, tx, id))
	if err != nil {
		return vfolder.VFolder{}, false, db.TranslateError(err, vfolder.Type(), op)
	}
	if !found {
		return vfolder.VFolder{}, false, errcode.NewEntity(vfolder.Type(), op, errcode.NotFound)
	}
	cur := toVFolder(sqlgen.GetVFolderRow(locked))
	var out vfolder.VFolder
	switch req.move {
	case moveSoftDelete:
		out, err = s.softDelete(ctx, tx, cur)
	case moveRestore:
		out, err = s.restore(ctx, tx, cur)
	case movePurge:
		out, err = s.requestPurge(ctx, tx, cur, req.purge)
	}
	if err != nil {
		return vfolder.VFolder{}, false, err
	}
	changed := out.State != cur.State || out.DesiredState != cur.DesiredState || (out.ForceRequestedAt == nil) != (cur.ForceRequestedAt == nil)
	items := []vfolder.VFolder{out}
	if err := s.fill(ctx, tx, items); err != nil {
		return vfolder.VFolder{}, false, err
	}
	return items[0], changed, nil
}

func (s *Store) softDelete(ctx context.Context, tx pgx.Tx, cur vfolder.VFolder) (vfolder.VFolder, error) {
	if cur.State == lifecycle.StateDeleted {
		return cur, nil
	}
	if err := vfolder.CheckUpdatable(cur.State); err != nil {
		return vfolder.VFolder{}, errcode.NewEntity(vfolder.Type(), errcode.SoftDelete, errcode.Conflict).WithMsg("only a ready or failed vfolder is soft deleted")
	}
	mounted, err := s.q.MountedByUnfinishedKernel(ctx, tx, cur.ID)
	switch {
	case err != nil:
		return vfolder.VFolder{}, db.TranslateError(err, vfolder.Type(), errcode.SoftDelete)
	case mounted:
		return vfolder.VFolder{}, vfolder.ErrMounted()
	}
	deployments, err := s.q.DeploymentsMountingByReplica(ctx, tx, &cur.ID)
	switch {
	case err != nil:
		return vfolder.VFolder{}, db.TranslateError(err, vfolder.Type(), errcode.SoftDelete)
	case len(deployments) > 0:
		return vfolder.VFolder{}, vfolder.ErrMountedByDeployment(deployments)
	}
	source, err := s.q.IsCloneSource(ctx, tx, &cur.ID)
	switch {
	case err != nil:
		return vfolder.VFolder{}, db.TranslateError(err, vfolder.Type(), errcode.SoftDelete)
	case source:
		return vfolder.VFolder{}, vfolder.ErrCloneSourceOf()
	}
	r, found, err := db.Optional(s.q.SoftDeleteVFolder(ctx, tx, cur.ID))
	switch {
	case err != nil:
		return vfolder.VFolder{}, db.TranslateError(err, vfolder.Type(), errcode.SoftDelete)
	case !found:
		return vfolder.VFolder{}, errcode.NewEntity(vfolder.Type(), errcode.SoftDelete, errcode.Conflict).WithMsg("the purge of the vfolder is requested")
	}
	return s.recorded(ctx, tx, toVFolder(sqlgen.GetVFolderRow(r)), cur.State)
}

func (s *Store) restore(ctx context.Context, tx pgx.Tx, cur vfolder.VFolder) (vfolder.VFolder, error) {
	if cur.State != lifecycle.StateDeleted {
		if cur.State == lifecycle.StateReady || cur.State == vfolder.StateFailed {
			return cur, nil
		}
		return vfolder.VFolder{}, vfolder.ErrRestoreBlocked()
	}
	from, err := s.q.DeletedFromState(ctx, tx, cur.ID.UUID())
	if err != nil {
		return vfolder.VFolder{}, db.TranslateError(err, vfolder.Type(), errcode.Restore)
	}
	to := lifecycle.State(from)
	if to != vfolder.StateFailed {
		to = lifecycle.StateReady
	}
	r, found, err := db.Optional(s.q.RestoreVFolder(ctx, tx, sqlgen.RestoreVFolderParams{ID: cur.ID, ToState: string(to)}))
	switch {
	case err != nil:
		return vfolder.VFolder{}, db.TranslateError(err, vfolder.Type(), errcode.Restore)
	case !found:
		return vfolder.VFolder{}, vfolder.ErrRestoreBlocked()
	}
	return s.recorded(ctx, tx, toVFolder(sqlgen.GetVFolderRow(r)), lifecycle.StateDeleted)
}

func (s *Store) requestPurge(ctx context.Context, tx pgx.Tx, cur vfolder.VFolder, opts vfolder.PurgeOptions) (vfolder.VFolder, error) {
	if cur.DesiredState == lifecycle.DesiredPurged {
		return s.forcePurge(ctx, tx, cur, opts)
	}
	if cur.State != lifecycle.StateDeleted {
		return vfolder.VFolder{}, vfolder.ErrNotDeleted()
	}
	if err := s.checkPurgeable(ctx, tx, cur.ID, opts); err != nil {
		return vfolder.VFolder{}, err
	}
	r, found, err := db.Optional(s.q.RequestPurgeVFolder(ctx, tx, sqlgen.RequestPurgeVFolderParams{ID: cur.ID, Force: opts.Force}))
	switch {
	case err != nil:
		return vfolder.VFolder{}, db.TranslateError(err, vfolder.Type(), errcode.Purge)
	case !found:
		return vfolder.VFolder{}, vfolder.ErrNotDeleted()
	}
	err = s.history.RecordDesiredState(ctx, tx, history.DesiredStateChange{Target: cur.ID.Runtime(), From: lifecycle.NoRequest, To: lifecycle.DesiredPurged})
	if err != nil {
		return vfolder.VFolder{}, err
	}
	return toVFolder(sqlgen.GetVFolderRow(r)), nil
}

// forcePurge adds force to a purge that is already requested. A request without force, and a
// purge that is already forced, return the vfolder as it is. The added force is in the audit
// log only; the history keeps the desired state change of the first request.
func (s *Store) forcePurge(ctx context.Context, tx pgx.Tx, cur vfolder.VFolder, opts vfolder.PurgeOptions) (vfolder.VFolder, error) {
	if !opts.Force || cur.ForceRequestedAt != nil {
		return cur, nil
	}
	r, found, err := db.Optional(s.q.ForcePurgeVFolder(ctx, tx, cur.ID))
	switch {
	case err != nil:
		return vfolder.VFolder{}, db.TranslateError(err, vfolder.Type(), errcode.Purge)
	case !found:
		return cur, nil
	}
	return toVFolder(sqlgen.GetVFolderRow(r)), nil
}

// checkPurgeable refuses a purge an active deployment or a model card stands in the way of. A
// forced purge skips the deployments and deletes the model cards, and so does the cascade
// option for the model cards.
func (s *Store) checkPurgeable(ctx context.Context, tx pgx.Tx, id entity.VFolderID, opts vfolder.PurgeOptions) error {
	if !opts.Force {
		used, err := s.q.UsedByActiveDeployment(ctx, tx, &id)
		switch {
		case err != nil:
			return db.TranslateError(err, vfolder.Type(), errcode.Purge)
		case used:
			return vfolder.ErrDeployed()
		}
	}
	named, err := s.q.NamedByModelCard(ctx, tx, id)
	switch {
	case err != nil:
		return db.TranslateError(err, vfolder.Type(), errcode.Purge)
	case !named:
		return nil
	case !opts.CascadeModelCard && !opts.Force:
		return vfolder.ErrModelCard()
	}
	cards, err := s.q.DeleteModelCardsOfVFolder(ctx, tx, id)
	if err != nil {
		return db.TranslateError(err, vfolder.Type(), errcode.Purge)
	}
	for _, c := range cards {
		if err := s.graph.Teardown(ctx, tx, c.Runtime()); err != nil {
			return err
		}
	}
	return nil
}

// recorded writes the transition record of a request that changed the row and returns the row.
func (s *Store) recorded(ctx context.Context, tx pgx.Tx, v vfolder.VFolder, from lifecycle.State) (vfolder.VFolder, error) {
	err := s.history.RecordState(ctx, tx, history.StateChange{Target: v.ID.Runtime(), From: from, To: v.State})
	return v, err
}
