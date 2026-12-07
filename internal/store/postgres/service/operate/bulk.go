package operate

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/postgres"
	"github.com/lablup/backend.ai/internal/store/postgres/audit"
)

// BulkCall is a partial bulk operation: the ids in request order and the body of one id.
// The ids are validated before the call.
type BulkCall[I ID, T any] struct {
	Op    rbac.BulkOp
	IDs   []I
	Apply func(ctx context.Context, tx pgx.Tx, id I) (T, error)
}

// Bulk runs a partial bulk operation as one transaction. Gate.Bulk decides every item
// first; a denied item is a failure with a Forbidden error and its body does not run. Each
// other item runs in its own savepoint, so its failure undoes only its own writes. Every
// item gets an audit entry of how it ended. A principal-less context or a failure of the
// transaction is an error of the whole operation.
func Bulk[I ID, T any](ctx context.Context, env Env, c BulkCall[I, T]) (query.Partial[I, T], error) {
	return postgres.InTxValue(ctx, env.Pool, func(tx pgx.Tx) (query.Partial[I, T], error) {
		var res query.Partial[I, T]
		keys := make([]entity.RuntimeID, len(c.IDs))
		for i, id := range c.IDs {
			keys[i] = id.Runtime()
		}
		decision, err := env.Gate.Bulk(ctx, tx, c.Op, keys)
		if err != nil {
			return res, err
		}
		denied := make(map[entity.RuntimeID]struct{}, len(decision.Denied))
		for _, k := range decision.Denied {
			denied[k] = struct{}{}
		}
		for _, id := range c.IDs {
			key := id.Runtime()
			done := attempted[T]{result: audit.Refused}
			if _, no := denied[key]; no {
				done.err = errcode.NewEntity(c.Op.EntityType, c.Op.CodeOperation, errcode.Forbidden)
			} else {
				done = attemptItem(ctx, tx, c.Apply, id)
			}
			entry := audit.Entry{Operation: c.Op.Operation, Targets: []entity.RuntimeID{key}, Result: done.result, Err: done.err}
			if err := env.Audit.Record(ctx, tx, entry); err != nil {
				return res, err
			}
			if done.err != nil {
				res.Failed = append(res.Failed, query.Failure[I]{ID: id, Err: done.err})
				continue
			}
			res.Successes = append(res.Successes, done.value)
		}
		return res, nil
	})
}

// attemptItem runs an item in a savepoint.
func attemptItem[I ID, T any](ctx context.Context, tx pgx.Tx, apply func(context.Context, pgx.Tx, I) (T, error), id I) attempted[T] {
	a := attempted[T]{result: audit.Failed}
	a.err = pgx.BeginFunc(ctx, tx, func(sp pgx.Tx) error {
		v, err := apply(ctx, sp, id)
		if err != nil {
			return err
		}
		a.value = v
		a.result = audit.Succeeded
		return nil
	})
	if a.err != nil {
		var zero T
		a.value, a.result = zero, audit.Failed
	}
	return a
}
