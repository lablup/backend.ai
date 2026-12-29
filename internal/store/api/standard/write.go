package standard

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Update changes the fields of the input on the row of the item. An input that changes no
// field reads the row and returns it when Updatable passes.
func Update[I pipeline.ID, U UpdateInput, B UpdateItem[I, U], T any](ctx context.Context, env Env, rows Edit[I, U, T], item B) (T, error) {
	return pipeline.Write(ctx, env.Pipeline, updateWrite[I, U, T]{rows: rows, item: updateItem[I, U]{id: item.ItemID(), in: item.ItemInput()}})
}

// updateItem is the id and the input of one update.
type updateItem[I pipeline.ID, U UpdateInput] struct {
	id I
	in U
}

type updateWrite[I pipeline.ID, U UpdateInput, T any] struct {
	rows Edit[I, U, T]
	item updateItem[I, U]
}

func (w updateWrite[I, U, T]) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: w.rows.Ops().Update, ID: w.item.id.Runtime()}
}

func (w updateWrite[I, U, T]) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (T, error) {
	return update(ctx, tx, w.rows, w.item)
}

// AuditTargets names, besides the row, the entities the update of an Edit changed, for an Edit
// that implements pipeline.AuditTargeter.
func (w updateWrite[I, U, T]) AuditTargets(v T) []entity.RuntimeID {
	if t, ok := w.rows.(pipeline.AuditTargeter[T]); ok {
		return t.AuditTargets(v)
	}
	return nil
}

func update[I pipeline.ID, U UpdateInput, T any](ctx context.Context, tx pgx.Tx, rows Edit[I, U, T], item updateItem[I, U]) (T, error) {
	var zero T
	if err := item.in.Validate(); err != nil {
		return zero, err
	}
	if item.in.IsEmpty() {
		cur, err := rows.Read(ctx, tx, item.id, errcode.Update)
		if err != nil {
			return zero, err
		}
		return cur, rows.Updatable(cur)
	}
	u, err := row.Update(ctx, tx, rows.UpdateRow(item.id, item.in))
	if err != nil {
		return zero, err
	}
	if u.Change == row.Missing {
		return zero, errcode.NewEntity(rows.Type(), errcode.Update, errcode.NotFound)
	}
	return u.Value, nil
}

// PartialBulkUpdate updates the row of each item. An item that fails is in Failed and does
// not undo the others.
func PartialBulkUpdate[I pipeline.ID, U UpdateInput, B UpdateItem[I, U], T any](ctx context.Context, env Env, rows Edit[I, U, T], items []B) (query.Partial[I, T], error) {
	list := make(ids[I], len(items))
	inputs := make(map[I]U, len(items))
	for i, it := range items {
		list[i] = it.ItemID()
		inputs[it.ItemID()] = it.ItemInput()
	}
	if err := rows.ValidateIDs(rows.Ops().PartialBulkUpdate.CodeOperation, list); err != nil {
		return query.Partial[I, T]{}, err
	}
	return pipeline.WriteBulk(ctx, env.Pipeline, bulkUpdate[I, U, T]{ids: list, rows: rows, inputs: inputs})
}

type bulkUpdate[I pipeline.ID, U UpdateInput, T any] struct {
	ids[I]
	rows   Edit[I, U, T]
	inputs map[I]U
}

func (w bulkUpdate[I, U, T]) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: w.rows.Ops().PartialBulkUpdate, Kind: rbac.BulkEntities}
}

func (w bulkUpdate[I, U, T]) Write(ctx context.Context, tx pgx.Tx, id I) (T, error) {
	return update(ctx, tx, w.rows, updateItem[I, U]{id: id, in: w.inputs[id]})
}

// move is a lifetime request.
type move int

const (
	moveSoftDelete move = iota
	moveRestore
	movePurge
)

// SoftDelete changes state to deleted. A deleted row stays as it is.
func SoftDelete[I pipeline.ID, T any](ctx context.Context, env Env, rows Lifetime[I, T], id I) (T, error) {
	return lifetime(ctx, env, lifetimeRequest[I, T]{rows: rows, id: id, move: moveSoftDelete})
}

// Restore changes state to ready. A ready row stays as it is.
func Restore[I pipeline.ID, T any](ctx context.Context, env Env, rows Lifetime[I, T], id I) (T, error) {
	return lifetime(ctx, env, lifetimeRequest[I, T]{rows: rows, id: id, move: moveRestore})
}

// Purge requests the permanent deletion: desired_state becomes purged, and repeating it
// returns the same row. It does not delete the row: the worker does. After the commit of a
// request that changed desired_state it tells the Waker; a repeated request does not.
func Purge[I pipeline.ID, T any](ctx context.Context, env Env, rows Lifetime[I, T], id I) (T, error) {
	return lifetime(ctx, env, lifetimeRequest[I, T]{rows: rows, id: id, move: movePurge})
}

// lifetimeRequest is one lifetime request on one row.
type lifetimeRequest[I pipeline.ID, T any] struct {
	rows Lifetime[I, T]
	id   I
	move move
}

func lifetime[I pipeline.ID, T any](ctx context.Context, env Env, r lifetimeRequest[I, T]) (T, error) {
	var zero T
	u, err := pipeline.Write(ctx, env.Pipeline, lifetimeWrite[I, T]{lifetimeRequest: r, history: env.History})
	if err != nil {
		return zero, err
	}
	if r.move == movePurge && u.Change == row.Changed {
		env.Wakeup.Notify(r.rows.Type())
	}
	return u.Value, nil
}

type lifetimeWrite[I pipeline.ID, T any] struct {
	lifetimeRequest[I, T]
	history *history.Writer
}

func (w lifetimeWrite[I, T]) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: operation(w.rows.Ops(), w.move), ID: w.id.Runtime()}
}

func (w lifetimeWrite[I, T]) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (row.Updated[T], error) {
	return applyMove(ctx, tx, w.history, w.lifetimeRequest)
}

// operation is the operation of the move on one row.
func operation(ops Ops, m move) rbac.SingleOp {
	switch m {
	case moveSoftDelete:
		return ops.SoftDelete
	case moveRestore:
		return ops.Restore
	case movePurge:
		return ops.Purge
	}
	return ops.SoftDelete
}

// bulkOperation is the operation of the move on each row of a list.
func bulkOperation(ops Ops, m move) rbac.BulkOp {
	switch m {
	case moveSoftDelete:
		return ops.PartialBulkSoftDelete
	case moveRestore:
		return ops.PartialBulkRestore
	case movePurge:
		return ops.PartialBulkPurge
	}
	return ops.PartialBulkSoftDelete
}

// applyMove runs one lifetime request in the transaction: the statement of the row,
// NotFound for a row that does not exist, and the transition record of a change that
// happened. A request that finds the row as asked writes nothing and records nothing.
func applyMove[I pipeline.ID, T any](ctx context.Context, tx pgx.Tx, h *history.Writer, r lifetimeRequest[I, T]) (row.Updated[T], error) {
	var (
		u   row.Updated[T]
		err error
	)
	switch r.move {
	case moveSoftDelete:
		u, err = row.Update(ctx, tx, r.rows.SoftDeleteRow(r.id))
	case moveRestore:
		u, err = row.Update(ctx, tx, r.rows.RestoreRow(r.id))
	case movePurge:
		u, err = row.RequestPurge(ctx, tx, r.rows.RequestPurgeRow(r.id))
	}
	if err != nil {
		return row.Updated[T]{}, err
	}
	switch u.Change {
	case row.Missing:
		return row.Updated[T]{}, errcode.NewEntity(r.rows.Type(), operation(r.rows.Ops(), r.move).CodeOperation, errcode.NotFound)
	case row.Changed:
		if err := record(ctx, tx, h, r); err != nil {
			return row.Updated[T]{}, err
		}
	case row.Unchanged:
	}
	return u, nil
}

// record writes the transition record of a lifetime request that changed the row.
func record[I pipeline.ID, T any](ctx context.Context, tx pgx.Tx, h *history.Writer, r lifetimeRequest[I, T]) error {
	target := r.id.Runtime()
	switch r.move {
	case moveSoftDelete:
		return h.RecordState(ctx, tx, history.StateChange{Target: target, From: lifecycle.StateReady, To: lifecycle.StateDeleted})
	case moveRestore:
		return h.RecordState(ctx, tx, history.StateChange{Target: target, From: lifecycle.StateDeleted, To: lifecycle.StateReady})
	case movePurge:
		return h.RecordDesiredState(ctx, tx, history.DesiredStateChange{Target: target, From: lifecycle.NoRequest, To: lifecycle.DesiredPurged})
	}
	return nil
}

// PartialBulkSoftDelete soft deletes each row of ids.
func PartialBulkSoftDelete[I pipeline.ID, T any](ctx context.Context, env Env, rows Lifetime[I, T], list []I) (query.Partial[I, T], error) {
	return bulkLifetime(ctx, env, bulkRequest[I, T]{rows: rows, ids: list, move: moveSoftDelete})
}

// PartialBulkRestore restores each row of ids.
func PartialBulkRestore[I pipeline.ID, T any](ctx context.Context, env Env, rows Lifetime[I, T], list []I) (query.Partial[I, T], error) {
	return bulkLifetime(ctx, env, bulkRequest[I, T]{rows: rows, ids: list, move: moveRestore})
}

// PartialBulkPurge requests the permanent deletion of each row of ids. After the commit it
// tells the Waker once when a succeeded item changed desired_state; items that repeat a
// request, are refused or fail do not count.
func PartialBulkPurge[I pipeline.ID, T any](ctx context.Context, env Env, rows Lifetime[I, T], list []I) (query.Partial[I, T], error) {
	return bulkLifetime(ctx, env, bulkRequest[I, T]{rows: rows, ids: list, move: movePurge})
}

// bulkRequest is one lifetime request on each row of a list.
type bulkRequest[I pipeline.ID, T any] struct {
	rows Lifetime[I, T]
	ids  ids[I]
	move move
}

func bulkLifetime[I pipeline.ID, T any](ctx context.Context, env Env, r bulkRequest[I, T]) (query.Partial[I, T], error) {
	if err := r.rows.ValidateIDs(bulkOperation(r.rows.Ops(), r.move).CodeOperation, r.ids); err != nil {
		return query.Partial[I, T]{}, err
	}
	res, err := pipeline.WriteBulk(ctx, env.Pipeline, bulkLifetimeWrite[I, T]{ids: r.ids, rows: r.rows, move: r.move, history: env.History})
	if err != nil {
		return query.Partial[I, T]{}, err
	}
	if r.move == movePurge {
		for _, u := range res.Successes {
			if u.Change == row.Changed {
				env.Wakeup.Notify(r.rows.Type())
				break
			}
		}
	}
	return values(res), nil
}

// values is the rows of the successes of a bulk lifetime request.
func values[I pipeline.ID, T any](res query.Partial[I, row.Updated[T]]) query.Partial[I, T] {
	out := query.Partial[I, T]{Failed: res.Failed}
	if len(res.Successes) > 0 {
		out.Successes = make([]T, len(res.Successes))
		for i, u := range res.Successes {
			out.Successes[i] = u.Value
		}
	}
	return out
}

type bulkLifetimeWrite[I pipeline.ID, T any] struct {
	ids[I]
	rows    Lifetime[I, T]
	move    move
	history *history.Writer
}

func (w bulkLifetimeWrite[I, T]) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: bulkOperation(w.rows.Ops(), w.move), Kind: rbac.BulkEntities}
}

func (w bulkLifetimeWrite[I, T]) Write(ctx context.Context, tx pgx.Tx, id I) (row.Updated[T], error) {
	return applyMove(ctx, tx, w.history, lifetimeRequest[I, T]{rows: w.rows, id: id, move: w.move})
}
