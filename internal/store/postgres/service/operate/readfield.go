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

// FieldReadCall is a read of the field rows of one target. A row outlives its target, so
// the target needs no row: the principal that may not read the target but passes the
// global read of the field rows reads them too.
type FieldReadCall[T any] struct {
	// Op is the read of the target, the owner of the rows.
	Op rbac.SingleOp
	// Global is the read of the field rows as a whole.
	Global rbac.GlobalOp
	Target entity.RuntimeID
	Read   postgres.ReadTarget
	Body   Body[T]
}

// ReadField runs the read of the field rows of a target in one transaction on the pool of
// c.Read: the gate, then the body. It records no audit entry. The gate passes when the
// principal may read the target (Gate.Single) or passes c.Global (Gate.Global), so the rows
// of a purged target, which has no node left, are read through the global read only. A
// principal that passes neither gets the same InvalidInput as Lookup, whether the target
// exists or not.
func ReadField[T any](ctx context.Context, env Env, c FieldReadCall[T]) (T, error) {
	var zero T
	p, err := principal(ctx, c.Op.Operation)
	if err != nil {
		return zero, err
	}
	return read(ctx, env, gatedRead[T]{
		target: c.Read,
		gate: func(ctx context.Context, tx pgx.Tx) error {
			err := env.Gate.Single(ctx, tx, c.Op, c.Target)
			if err == nil {
				return nil
			}
			if !errors.Is(err, errcode.Forbidden) {
				return err
			}
			switch gerr := env.Gate.Global(ctx, tx, c.Global); {
			case gerr == nil:
				return nil
			case !errors.Is(gerr, errcode.Forbidden):
				return gerr
			}
			return unresolvable(p, c.Op.Operation, err)
		},
		body: c.Body,
	})
}
