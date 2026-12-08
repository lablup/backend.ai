package operate

import (
	"context"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/postgres"
)

// Readable is the entities on the other side of the rows that the principal may read: all of
// them for a principal that passes every decision, else the ones in IDs.
type Readable struct {
	All bool
	IDs []entity.RuntimeID
}

// NestedReadCall is a read of the rows under several parents, such as the relations of a
// list of domains. Parents are the parents in request order, Ends names the entities on the
// other side of the rows under the allowed parents, and Body reads the pages of the allowed
// parents once, keeping the rows whose end is readable.
type NestedReadCall[I ID, T any] struct {
	Op      rbac.BulkOp
	Read    postgres.ReadTarget
	Parents []I
	// Ends returns the entities on the other side of the rows under parents. The frame
	// decides each of them with the permission of Op; an entity the principal may not read
	// is left out of Readable. It is not called for no allowed parent or for a principal that
	// passes every decision.
	Ends func(ctx context.Context, tx pgx.Tx, parents []I) ([]entity.RuntimeID, error)
	// Body returns one answer per parent of parents, in order, from the rows whose end is
	// readable.
	Body func(ctx context.Context, tx pgx.Tx, parents []I, readable Readable) ([]T, error)
}

// ReadNested runs a read of the rows under several parents as one transaction on the pool
// of c.Read. Gate.Bulk decides every parent, and a denied parent is a failure with a
// Forbidden error. Gate.Bulk then decides every entity of Ends of the allowed parents, and a
// row whose end is denied is not read, as if it did not exist. The body runs once for all the
// allowed parents. It records no audit entry. No parent is an empty result; a parent named
// twice is InvalidInput.
func ReadNested[I ID, T any](ctx context.Context, env Env, c NestedReadCall[I, T]) (query.Partial[I, T], error) {
	if _, err := principal(ctx, c.Op.Operation); err != nil {
		return query.Partial[I, T]{}, err
	}
	if len(c.Parents) == 0 {
		return query.Partial[I, T]{}, nil
	}
	if hasDuplicate(c.Parents) {
		return query.Partial[I, T]{}, invalidInput(c.Op.Operation, "an entity is named twice")
	}
	return postgres.InReadTxValue(ctx, env.readPool(ctx, c.Read), func(tx pgx.Tx) (query.Partial[I, T], error) {
		var out query.Partial[I, T]
		keys := make([]entity.RuntimeID, len(c.Parents))
		for i, id := range c.Parents {
			keys[i] = id.Runtime()
		}
		denied, err := env.denied(ctx, tx, c.Op, keys)
		if err != nil {
			return out, err
		}
		allowed := make([]I, 0, len(c.Parents))
		for _, id := range c.Parents {
			if _, no := denied[id.Runtime()]; no {
				out.Failed = append(out.Failed, query.Failure[I]{ID: id, Err: forbidden(c.Op.Operation)})
				continue
			}
			allowed = append(allowed, id)
		}
		if len(allowed) == 0 {
			return out, nil
		}
		all, err := env.Gate.Unrestricted(ctx, c.Op.Operation)
		if err != nil {
			return out, err
		}
		readable := Readable{All: all}
		if !all {
			ends, err := c.Ends(ctx, tx, allowed)
			if err != nil {
				return out, err
			}
			ends = slices.Compact(slices.SortedFunc(slices.Values(ends), compareRuntimeID))
			if len(ends) > 0 {
				decision, err := env.Gate.Bulk(ctx, tx, c.Op, ends)
				if err != nil {
					return out, err
				}
				readable.IDs = decision.Allowed
			}
		}
		out.Successes, err = c.Body(ctx, tx, allowed, readable)
		return out, err
	})
}
