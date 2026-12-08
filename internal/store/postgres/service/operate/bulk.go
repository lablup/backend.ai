package operate

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/postgres"
	"github.com/lablup/backend.ai/internal/store/postgres/audit"
	"github.com/lablup/backend.ai/internal/store/postgres/writepos"
)

// BulkCall is a partial bulk operation: the ids in request order and the body of one id.
// The ids are in request order.
type BulkCall[I ID, T any] struct {
	Op    rbac.BulkOp
	IDs   []I
	Apply func(ctx context.Context, tx pgx.Tx, id I) (T, error)
}

// BulkReadCall is a partial bulk read: the ids in request order and the read of one id.
// The ids are validated before the call: at least one and each once.
type BulkReadCall[I ID, T any] struct {
	Op    rbac.BulkOp
	Read  postgres.ReadTarget
	IDs   []I
	Apply func(ctx context.Context, tx pgx.Tx, id I) (T, error)
}

// AtomicBulkCall is an operation on every entity of a list that stands or falls as one.
// The ids are in request order.
type AtomicBulkCall[I ID, T any] struct {
	Op   rbac.BulkOp
	IDs  []I
	Body Body[T]
}

// Bulk runs a partial bulk operation as one transaction. Gate.Bulk decides every item
// first; a denied item is a failure with a Forbidden error and its body does not run. Each
// other item runs in its own savepoint, so its failure undoes only its own writes. Every
// item gets an audit entry of how it ended, and the entries share the action id. A failure
// of an item is not an error of the call; a context without a principal or a failure of
// the transaction is. No id is an empty result with no entry; an id named twice is
// InvalidInput with no entry.
func Bulk[I ID, T any](ctx context.Context, env Env, c BulkCall[I, T]) (query.Partial[I, T], error) {
	var res query.Partial[I, T]
	r, err := begin(ctx, c.Op.Operation, audit.KindBulk)
	if err != nil {
		return res, err
	}
	if len(c.IDs) == 0 {
		return res, nil
	}
	if hasDuplicate(c.IDs) {
		return res, invalidInput(c.Op.Operation, "an entity is named twice")
	}
	var changed bool
	res, err = postgres.InTxValue(ctx, env.Pools.Primary(), func(tx pgx.Tx) (query.Partial[I, T], error) {
		var out query.Partial[I, T]
		keys := make([]entity.RuntimeID, len(c.IDs))
		for i, id := range c.IDs {
			keys[i] = id.Runtime()
		}
		denied, err := env.denied(ctx, tx, c.Op, keys)
		if err != nil {
			return out, err
		}
		for _, id := range c.IDs {
			key := id.Runtime()
			var done attempted[T]
			if _, no := denied[key]; no {
				done = attempted[T]{outcome: outcome{result: audit.Refused, err: forbidden(c.Op.Operation), started: time.Now()}}
			} else {
				done = attemptItem(ctx, tx, c.Apply, id)
			}
			changed = changed || done.graphChanged
			if err := env.Audit.Record(ctx, tx, r.entry(done.outcome, []entity.RuntimeID{key}, nil, "")); err != nil {
				return out, err
			}
			if done.err != nil {
				out.Failed = append(out.Failed, query.Failure[I]{ID: id, Err: done.err})
				continue
			}
			out.Successes = append(out.Successes, done.value)
		}
		return out, nil
	})
	if err != nil {
		return query.Partial[I, T]{}, err
	}
	env.Positions.Record(ctx, env.Pools.Primary(), writepos.Written{User: r.actor, Permission: changed})
	return res, nil
}

// AtomicBulk runs an operation on every entity of the list as one: Gate.Bulk decides
// every id and one denied id refuses all, so the body does not run. The body runs once in
// the savepoint. Every id gets an audit entry that ends the same way, and the entries are
// one run. The error of the gate or the body is returned after the commit. No id is an empty result with no entry; an id named twice is
// InvalidInput with no entry.
func AtomicBulk[I ID, T any](ctx context.Context, env Env, c AtomicBulkCall[I, T]) (T, error) {
	r, err := begin(ctx, c.Op.Operation, audit.KindBulk)
	if err != nil {
		var zero T
		return zero, err
	}
	if len(c.IDs) == 0 {
		var zero T
		return zero, nil
	}
	if hasDuplicate(c.IDs) {
		var zero T
		return zero, invalidInput(c.Op.Operation, "an entity is named twice")
	}
	keys := make([]entity.RuntimeID, len(c.IDs))
	for i, id := range c.IDs {
		keys[i] = id.Runtime()
	}
	return write(ctx, env, r, step[T]{
		targets: keys,
		gate: func(ctx context.Context, tx pgx.Tx, targets []entity.RuntimeID) error {
			decision, err := env.Gate.Bulk(ctx, tx, c.Op, targets)
			if err != nil {
				return err
			}
			if len(decision.Denied) > 0 {
				return forbidden(c.Op.Operation)
			}
			return nil
		},
		body: c.Body,
	})
}

// ReadBulk runs a partial bulk read as one transaction on the pool of c.Read. Gate.Bulk
// decides every item first; a denied item is a failure with a Forbidden error. Each other
// item is read in its own savepoint, so a failed read does not abort the others. It
// records no audit entry. No id and an id named twice are InvalidInput.
func ReadBulk[I ID, T any](ctx context.Context, env Env, c BulkReadCall[I, T]) (query.Partial[I, T], error) {
	if _, err := principal(ctx, c.Op.Operation); err != nil {
		return query.Partial[I, T]{}, err
	}
	if len(c.IDs) == 0 {
		return query.Partial[I, T]{}, invalidInput(c.Op.Operation, "no entity is named")
	}
	if hasDuplicate(c.IDs) {
		return query.Partial[I, T]{}, invalidInput(c.Op.Operation, "an entity is named twice")
	}
	return postgres.InReadTxValue(ctx, env.readPool(ctx, c.Read), func(tx pgx.Tx) (query.Partial[I, T], error) {
		var out query.Partial[I, T]
		keys := make([]entity.RuntimeID, len(c.IDs))
		for i, id := range c.IDs {
			keys[i] = id.Runtime()
		}
		denied, err := env.denied(ctx, tx, c.Op, keys)
		if err != nil {
			return out, err
		}
		for _, id := range c.IDs {
			if _, no := denied[id.Runtime()]; no {
				out.Failed = append(out.Failed, query.Failure[I]{ID: id, Err: forbidden(c.Op.Operation)})
				continue
			}
			done := attemptItem(ctx, tx, c.Apply, id)
			if done.err != nil {
				out.Failed = append(out.Failed, query.Failure[I]{ID: id, Err: done.err})
				continue
			}
			out.Successes = append(out.Successes, done.value)
		}
		return out, nil
	})
}

// RelationBulkCall is a partial bulk operation on relations: the pairs in request order, the
// two ends of a pair and the body of one pair.
type RelationBulkCall[K comparable, T any] struct {
	Op    rbac.BulkOp
	Items []K
	Ends  func(K) [2]entity.RuntimeID
	Apply func(ctx context.Context, tx pgx.Tx, item K) (T, error)
}

// RelationBulk runs a partial bulk operation on relations as one transaction. Gate.Bulk
// decides every end first, and a pair with a denied end is a failure with a Forbidden error
// and its body does not run. Each other pair runs in its own savepoint, so its failure undoes
// only its own writes. Every pair gets an audit entry of the relation shape, with no entity
// and its two ends as scopes, and the entries share the action id. A failure of a pair is not
// an error of the call; a context without a principal or a failure of the transaction is. No
// pair is an empty result with no entry; a pair named twice is InvalidInput with no entry.
func RelationBulk[K comparable, T any](ctx context.Context, env Env, c RelationBulkCall[K, T]) (query.Partial[K, T], error) {
	var res query.Partial[K, T]
	r, err := begin(ctx, c.Op.Operation, audit.KindRelation)
	if err != nil {
		return res, err
	}
	if len(c.Items) == 0 {
		return res, nil
	}
	if hasDuplicate(c.Items) {
		return res, invalidInput(c.Op.Operation, "a relation is named twice")
	}
	var changed bool
	res, err = postgres.InTxValue(ctx, env.Pools.Primary(), func(tx pgx.Tx) (query.Partial[K, T], error) {
		var out query.Partial[K, T]
		var keys []entity.RuntimeID
		for _, item := range c.Items {
			ends := c.Ends(item)
			keys = append(keys, ends[0], ends[1])
		}
		denied, err := env.denied(ctx, tx, c.Op, slices.Compact(slices.SortedFunc(slices.Values(keys), compareRuntimeID)))
		if err != nil {
			return out, err
		}
		for _, item := range c.Items {
			ends := c.Ends(item)
			var done attempted[T]
			_, first := denied[ends[0]]
			_, second := denied[ends[1]]
			if first || second {
				done = attempted[T]{outcome: outcome{result: audit.Refused, err: forbidden(c.Op.Operation), started: time.Now()}}
			} else {
				done = attemptItem(ctx, tx, c.Apply, item)
			}
			changed = changed || done.graphChanged
			scopes := slices.Compact(slices.SortedFunc(slices.Values(ends[:]), compareRuntimeID))
			if err := env.Audit.Record(ctx, tx, r.entry(done.outcome, nil, scopes, "")); err != nil {
				return out, err
			}
			if done.err != nil {
				out.Failed = append(out.Failed, query.Failure[K]{ID: item, Err: done.err})
				continue
			}
			out.Successes = append(out.Successes, done.value)
		}
		return out, nil
	})
	if err != nil {
		return query.Partial[K, T]{}, err
	}
	env.Positions.Record(ctx, env.Pools.Primary(), writepos.Written{User: r.actor, Permission: changed})
	return res, nil
}

// RelationBulkReadCall is a partial bulk read of relations: the pairs in request order, the
// two ends of a pair and the read of one pair. The pairs are validated before the call: at
// least one and each once.
type RelationBulkReadCall[K comparable, T any] struct {
	Op    rbac.BulkOp
	Read  postgres.ReadTarget
	Items []K
	Ends  func(K) [2]entity.RuntimeID
	Apply func(ctx context.Context, tx pgx.Tx, item K) (T, error)
}

// ReadRelationBulk runs a partial bulk read of relations as one transaction on the pool of
// c.Read. Gate.Bulk decides every end first, and a pair with a denied end is a failure with a
// Forbidden error and its read does not run. Each other pair is read in its own savepoint. It
// records no audit entry. No pair and a pair named twice are InvalidInput.
func ReadRelationBulk[K comparable, T any](ctx context.Context, env Env, c RelationBulkReadCall[K, T]) (query.Partial[K, T], error) {
	if _, err := principal(ctx, c.Op.Operation); err != nil {
		return query.Partial[K, T]{}, err
	}
	if len(c.Items) == 0 {
		return query.Partial[K, T]{}, invalidInput(c.Op.Operation, "no relation is named")
	}
	if hasDuplicate(c.Items) {
		return query.Partial[K, T]{}, invalidInput(c.Op.Operation, "a relation is named twice")
	}
	return postgres.InReadTxValue(ctx, env.readPool(ctx, c.Read), func(tx pgx.Tx) (query.Partial[K, T], error) {
		var out query.Partial[K, T]
		var keys []entity.RuntimeID
		for _, item := range c.Items {
			ends := c.Ends(item)
			keys = append(keys, ends[0], ends[1])
		}
		denied, err := env.denied(ctx, tx, c.Op, slices.Compact(slices.SortedFunc(slices.Values(keys), compareRuntimeID)))
		if err != nil {
			return out, err
		}
		for _, item := range c.Items {
			ends := c.Ends(item)
			_, first := denied[ends[0]]
			_, second := denied[ends[1]]
			if first || second {
				out.Failed = append(out.Failed, query.Failure[K]{ID: item, Err: forbidden(c.Op.Operation)})
				continue
			}
			done := attemptItem(ctx, tx, c.Apply, item)
			if done.err != nil {
				out.Failed = append(out.Failed, query.Failure[K]{ID: item, Err: done.err})
				continue
			}
			out.Successes = append(out.Successes, done.value)
		}
		return out, nil
	})
}

// hasDuplicate reports whether an id is in the list twice.
func hasDuplicate[K comparable](ids []K) bool {
	seen := make(map[K]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return true
		}
		seen[id] = struct{}{}
	}
	return false
}
