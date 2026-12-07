package operate

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/postgres"
	"github.com/lablup/backend.ai/internal/store/postgres/audit"
	"github.com/lablup/backend.ai/internal/store/postgres/writepos"
)

// FieldRef is the id type of a field row.
type FieldRef interface {
	comparable
	String() string
	FieldType() entity.Type
}

// FieldCall is an operation on one field row. The row has no permission of its own: the
// entity that owns it answers for it.
type FieldCall[F FieldRef, T any] struct {
	// Op is the operation on the owner.
	Op rbac.SingleOp
	ID F
	// Owner reads the entity that owns the row. It returns the NotFound error of the row
	// when there is none.
	Owner func(ctx context.Context, tx pgx.Tx) (entity.RuntimeID, error)
	Body  func(ctx context.Context, tx pgx.Tx, owner entity.RuntimeID) (T, error)
}

// FieldBulkCall is a partial bulk operation on field rows.
type FieldBulkCall[F FieldRef, T any] struct {
	// Op is the operation on each owner.
	Op  rbac.BulkOp
	IDs []F
	// Owners reads the owner of each row; a row with no owner is absent from the map.
	Owners func(ctx context.Context, tx pgx.Tx, ids []F) (map[F]entity.RuntimeID, error)
	// Missing is the NotFound error of a row with no owner.
	Missing func(id F) error
	Apply   func(ctx context.Context, tx pgx.Tx, id F, owner entity.RuntimeID) (T, error)
}

// Field runs the operation on a field row as the operation of its owner: Owner reads the
// owner first, in the transaction and outside the savepoint, and its error is returned
// with no entry; so is the same InvalidInput of Lookup for an owner that is missing or not
// readable by a user other than a superadmin. Then the gate decides the owner and the body runs, like Single. The
// entry names the owner and the description names the row.
func Field[F FieldRef, T any](ctx context.Context, env Env, c FieldCall[F, T]) (T, error) {
	r, err := begin(ctx, c.Op.Operation, audit.KindSingleEntity)
	if err != nil {
		var zero T
		return zero, err
	}
	p, err := principal(ctx, c.Op.Operation)
	if err != nil {
		var zero T
		return zero, err
	}
	readOp := readOf(c.Op.Operation)
	var owner entity.RuntimeID
	return write(ctx, env, r, step[T]{
		note: fieldNote(c.ID),
		prepare: func(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
			found, err := c.Owner(ctx, tx)
			if err != nil {
				return nil, unresolvable(p, readOp.Operation, err)
			}
			if err := env.Gate.Single(ctx, tx, readOp, found); err != nil {
				return nil, unresolvable(p, readOp.Operation, err)
			}
			owner = found
			return []entity.RuntimeID{found}, nil
		},
		gate: func(ctx context.Context, tx pgx.Tx, targets []entity.RuntimeID) error {
			return env.Gate.Single(ctx, tx, c.Op, targets[0])
		},
		body: func(ctx context.Context, tx pgx.Tx) (T, error) { return c.Body(ctx, tx, owner) },
	})
}

// FieldBulk runs a partial bulk operation on field rows. The owners are read first, in
// the transaction. A row with no owner is a failure with the Missing error, and no owner
// at all is the Missing error of the first row for the whole call. A principal other than
// a superadmin gets a missing owner and an owner it may not read as the same InvalidInput,
// as Lookup does; neither has an entry. Gate.Bulk then decides the distinct owners: a row
// of a denied owner is a failure with a Forbidden error and its body does not run, and
// each other row runs in its own savepoint. Only a row whose owner the principal may read
// gets an entry, which names the owner and has the row in the description.
func FieldBulk[F FieldRef, T any](ctx context.Context, env Env, c FieldBulkCall[F, T]) (query.Partial[F, T], error) {
	var res query.Partial[F, T]
	r, err := begin(ctx, c.Op.Operation, audit.KindBulk)
	if err != nil {
		return res, err
	}
	if len(c.IDs) == 0 {
		return res, nil
	}
	if hasDuplicate(c.IDs) {
		return res, invalidInput(c.Op.Operation, "a field row is named twice")
	}
	p, err := principal(ctx, c.Op.Operation)
	if err != nil {
		return res, err
	}
	readOp := rbac.BulkOp{Operation: readOf(c.Op.Operation).Operation}
	var changed bool
	res, err = postgres.InTxValue(ctx, env.Pools.Primary(), func(tx pgx.Tx) (query.Partial[F, T], error) {
		var out query.Partial[F, T]
		owners, err := c.Owners(ctx, tx, c.IDs)
		if err != nil {
			return out, err
		}
		if len(owners) == 0 {
			return out, unresolvable(p, readOp.Operation, c.Missing(c.IDs[0]))
		}
		unreadable, err := env.denied(ctx, tx, readOp, distinctOwners(owners))
		if err != nil {
			return out, err
		}
		denied, err := env.denied(ctx, tx, c.Op, distinctOwners(owners))
		if err != nil {
			return out, err
		}
		apply := func(ctx context.Context, tx pgx.Tx, id F) (T, error) { return c.Apply(ctx, tx, id, owners[id]) }
		for _, id := range c.IDs {
			owner, ok := owners[id]
			if _, no := unreadable[owner]; !ok || no {
				missing := unresolvable(p, readOp.Operation, c.Missing(id))
				if ok {
					missing = unresolvable(p, readOp.Operation, forbidden(readOp.Operation))
				}
				out.Failed = append(out.Failed, query.Failure[F]{ID: id, Err: missing})
				continue
			}
			var done attempted[T]
			if _, no := denied[owner]; no {
				done = attempted[T]{outcome: outcome{result: audit.Refused, err: forbidden(c.Op.Operation), started: time.Now()}}
			} else {
				done = attemptItem(ctx, tx, apply, id)
			}
			changed = changed || done.graphChanged
			if err := env.Audit.Record(ctx, tx, r.entry(done.outcome, []entity.RuntimeID{owner}, nil, fieldNote(id))); err != nil {
				return out, err
			}
			if done.err != nil {
				out.Failed = append(out.Failed, query.Failure[F]{ID: id, Err: done.err})
				continue
			}
			out.Successes = append(out.Successes, done.value)
		}
		return out, nil
	})
	if err != nil {
		return query.Partial[F, T]{}, err
	}
	env.Positions.Record(ctx, env.Pools.Primary(), writepos.Written{User: r.actor, Permission: changed})
	return res, nil
}

// distinctOwners lists the owners once each.
func distinctOwners[F FieldRef](owners map[F]entity.RuntimeID) []entity.RuntimeID {
	distinct := make([]entity.RuntimeID, 0, len(owners))
	seen := make(map[entity.RuntimeID]struct{}, len(owners))
	for _, owner := range owners {
		if _, ok := seen[owner]; !ok {
			seen[owner] = struct{}{}
			distinct = append(distinct, owner)
		}
	}
	return distinct
}

// denied decides the entities with Gate.Bulk and returns the denied ones.
func (e Env) denied(ctx context.Context, tx pgx.Tx, op rbac.BulkOp, ids []entity.RuntimeID) (map[entity.RuntimeID]struct{}, error) {
	decision, err := e.Gate.Bulk(ctx, tx, op, ids)
	if err != nil {
		return nil, err
	}
	denied := make(map[entity.RuntimeID]struct{}, len(decision.Denied))
	for _, id := range decision.Denied {
		denied[id] = struct{}{}
	}
	return denied, nil
}

// fieldNote names the row in the description of an entry.
func fieldNote[F FieldRef](id F) string {
	return fmt.Sprintf(" (%s:%s)", id.FieldType(), id)
}

// readOf is the read of the entity type of op: the owner of a field row must be readable
// before the operation on it is decided.
func readOf(op rbac.Operation) rbac.SingleOp {
	return rbac.SingleOp{Operation: rbac.Operation{
		EntityType: op.EntityType, Permission: rbac.PermissionRead, ActionName: op.ActionName, CodeOperation: errcode.Read,
	}}
}
