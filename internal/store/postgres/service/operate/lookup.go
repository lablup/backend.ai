package operate

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/postgres"
)

// LookupCall is a read of one entity named by a natural key. Find resolves the key and
// returns its NotFound error when the key names nothing.
type LookupCall[I ID, T any] struct {
	// Op is the read of the entity type the key names.
	Op   rbac.SingleOp
	Read postgres.ReadTarget
	Find func(ctx context.Context, tx pgx.Tx) (I, error)
	Body func(ctx context.Context, tx pgx.Tx, id I) (T, error)
}

// LookupBulkCall is a read of the entities named by natural keys. Find resolves every key
// and returns its NotFound error when a key names nothing.
type LookupBulkCall[I ID, T any] struct {
	// Op is the read of the entity type the keys name.
	Op   rbac.BulkOp
	Read postgres.ReadTarget
	Find func(ctx context.Context, tx pgx.Tx) ([]I, error)
	Body func(ctx context.Context, tx pgx.Tx, ids []I) (T, error)
}

// Lookup runs a read by a natural key in one transaction on the pool of c.Read: the principal, then Find, then
// the gate on the id Find returned, then the body. It records no audit entry. A key that
// names nothing and a key the principal may not read are the same InvalidInput, so the
// answer does not tell whether the key exists. A superadmin passes every gate, so it gets
// the miss as the NotFound it is.
func Lookup[I ID, T any](ctx context.Context, env Env, c LookupCall[I, T]) (T, error) {
	var zero T
	p, err := principal(ctx, c.Op.Operation)
	if err != nil {
		return zero, err
	}
	return postgres.InReadTxValue(ctx, env.readPool(ctx, c.Read), func(tx pgx.Tx) (T, error) {
		id, err := c.Find(ctx, tx)
		if err != nil {
			return zero, unresolvable(p, c.Op.Operation, err)
		}
		if err := env.Gate.Single(ctx, tx, c.Op, id.Runtime()); err != nil {
			return zero, unresolvable(p, c.Op.Operation, err)
		}
		return c.Body(ctx, tx, id)
	})
}

// LookupBulk runs a read by natural keys like Lookup. One key that names nothing or one
// id the principal may not read is the same InvalidInput for the whole read.
func LookupBulk[I ID, T any](ctx context.Context, env Env, c LookupBulkCall[I, T]) (T, error) {
	var zero T
	p, err := principal(ctx, c.Op.Operation)
	if err != nil {
		return zero, err
	}
	return postgres.InReadTxValue(ctx, env.readPool(ctx, c.Read), func(tx pgx.Tx) (T, error) {
		ids, err := c.Find(ctx, tx)
		if err != nil {
			return zero, unresolvable(p, c.Op.Operation, err)
		}
		if hasDuplicate(ids) {
			return zero, invalidInput(c.Op.Operation, "an entity is named twice")
		}
		keys := make([]entity.RuntimeID, len(ids))
		for i, id := range ids {
			keys[i] = id.Runtime()
		}
		decision, err := env.Gate.Bulk(ctx, tx, c.Op, keys)
		if err != nil {
			return zero, err
		}
		if len(decision.Denied) > 0 {
			return zero, unresolvableError(c.Op.Operation)
		}
		return c.Body(ctx, tx, ids)
	})
}

// unresolvable maps the miss of a key and the refusal of its entity to one error. A
// superadmin gets every error as it is. Another error is returned as it is as well.
func unresolvable(p rbac.Principal, op rbac.Operation, err error) error {
	if p.Role == rbac.Superadmin {
		return err
	}
	if errors.Is(err, errcode.NotFound) || errors.Is(err, errcode.Forbidden) {
		return unresolvableError(op)
	}
	return err
}

// unresolvableError carries neither the key nor the id it resolved to: both are what the
// merged answer exists to withhold.
func unresolvableError(op rbac.Operation) error {
	return invalidInput(op, "cannot resolve the given "+string(op.EntityType)+" key")
}
