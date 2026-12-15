package standard

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// PurgeNow deletes the row of an entity that has no state at once, with its graph node, and
// returns the row as it was. The lock of the row, the delete and the teardown run in one
// transaction. It needs Env.Graph, and an entity the gate decides by its own id (Ops().Purge
// on the id): an entity decided by its owner does not use it. An id that does not exist is
// NotFound for a request the gate passed.
func PurgeNow[I pipeline.ID, T any](ctx context.Context, env Env, rows Immediate[I, T], id I) (T, error) {
	if env.Graph == nil {
		var zero T
		return zero, errNoGraph(rows.Type(), rows.Ops().Purge.CodeOperation)
	}
	return pipeline.Write(ctx, env.Pipeline, purgeNowWrite[I, T]{purger: purger[I, T]{rows: rows, graph: env.Graph}, id: id})
}

// purger is the delete of one row of an Immediate in a transaction.
type purger[I pipeline.ID, T any] struct {
	rows  Immediate[I, T]
	graph *graph.Writer
}

type purgeNowWrite[I pipeline.ID, T any] struct {
	purger[I, T]
	id I
}

func (w purgeNowWrite[I, T]) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: w.rows.Ops().Purge, ID: w.id.Runtime()}
}

func (w purgeNowWrite[I, T]) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (T, error) {
	return w.purge(ctx, tx, w.id)
}

// PartialBulkPurgeNow is PurgeNow for each row of list, each in its own savepoint. An item
// that fails is in Failed and does not undo the others.
func PartialBulkPurgeNow[I pipeline.ID, T any](ctx context.Context, env Env, rows Immediate[I, T], list []I) (query.Partial[I, T], error) {
	if env.Graph == nil {
		return query.Partial[I, T]{}, errNoGraph(rows.Type(), rows.Ops().PartialBulkPurge.CodeOperation)
	}
	if err := rows.ValidateIDs(rows.Ops().PartialBulkPurge.CodeOperation, list); err != nil {
		return query.Partial[I, T]{}, err
	}
	return pipeline.WriteBulk(ctx, env.Pipeline, bulkPurgeNow[I, T]{ids: list, purger: purger[I, T]{rows: rows, graph: env.Graph}})
}

type bulkPurgeNow[I pipeline.ID, T any] struct {
	ids[I]
	purger[I, T]
}

func (w bulkPurgeNow[I, T]) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: w.rows.Ops().PartialBulkPurge, Kind: rbac.BulkEntities}
}

func (w bulkPurgeNow[I, T]) Write(ctx context.Context, tx pgx.Tx, id I) (T, error) {
	return w.purge(ctx, tx, id)
}

// purge locks the row, deletes it with its graph node and returns it. A row that does
// not exist, or that the delete finds gone, is NotFound.
func (p purger[I, T]) purge(ctx context.Context, tx pgx.Tx, id I) (T, error) {
	var zero T
	cur, err := p.rows.Lock(ctx, tx, id, p.rows.Ops().Purge.CodeOperation)
	if err != nil {
		return zero, err
	}
	deleted, err := row.Purge(ctx, p.graph, tx, p.rows.PurgeRow(id))
	if err != nil {
		return zero, err
	}
	if !deleted {
		return zero, errcode.NewEntity(p.rows.Type(), p.rows.Ops().Purge.CodeOperation, errcode.NotFound)
	}
	return cur, nil
}

// errNoGraph is the error of an Env with no Graph: a wiring fault of the store.
func errNoGraph(t entity.Type, op errcode.Operation) error {
	return errcode.NewEntity(t, op, errcode.Internal).WithMsg("standard.Env.Graph is not set")
}
