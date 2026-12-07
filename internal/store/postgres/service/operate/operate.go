package operate

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/postgres"
	"github.com/lablup/backend.ai/internal/store/postgres/audit"
	rbacstore "github.com/lablup/backend.ai/internal/store/postgres/rbac"
	"github.com/lablup/backend.ai/internal/store/postgres/writepos"
)

// Env is what the operations run with.
type Env struct {
	Pool      *pgxpool.Pool
	Gate      *rbacstore.Gate
	Audit     audit.Recorder
	Positions *writepos.Recorder
}

// ID is the id type of an entity.
type ID interface {
	comparable
	Runtime() entity.RuntimeID
}

// Body reads, calls the rules and writes. An error of it is a failure.
type Body[T any] func(ctx context.Context, tx pgx.Tx) (T, error)

// SingleCall is an operation on one entity.
type SingleCall[I ID, T any] struct {
	Op   rbac.SingleOp
	ID   I
	Body Body[T]
}

// GlobalCall is an operation on the entity as a whole. TargetsOf names the entities of
// the audit entry from the result, as a create learns its target from it; it may be nil.
type GlobalCall[T any] struct {
	Op        rbac.GlobalOp
	TargetsOf func(T) []entity.RuntimeID
	Body      Body[T]
}

// Single runs the operation on one entity: the gate, the body and one audit entry, as
// one transaction. The error of the gate or the body is returned after the commit.
func Single[I ID, T any](ctx context.Context, env Env, c SingleCall[I, T]) (T, error) {
	r, err := begin(ctx, c.Op.Operation, audit.KindSingleEntity)
	if err != nil {
		var zero T
		return zero, err
	}
	return write(ctx, env, r, step[T]{
		targets: []entity.RuntimeID{c.ID.Runtime()},
		gate: func(ctx context.Context, tx pgx.Tx, targets []entity.RuntimeID) error {
			return env.Gate.Single(ctx, tx, c.Op, targets[0])
		},
		body: c.Body,
	})
}

// Global runs the operation on the entity as a whole, like Single. The entry names the
// entities of TargetsOf, or none, and then the entity type of the operation.
func Global[T any](ctx context.Context, env Env, c GlobalCall[T]) (T, error) {
	r, err := begin(ctx, c.Op.Operation, audit.KindGlobal)
	if err != nil {
		var zero T
		return zero, err
	}
	return write(ctx, env, r, step[T]{
		targetsOf: c.TargetsOf,
		gate: func(ctx context.Context, tx pgx.Tx, _ []entity.RuntimeID) error {
			return env.Gate.Global(ctx, tx, c.Op)
		},
		body: c.Body,
	})
}

// ReadSingle runs a read of one entity: the gate, then the body, as one transaction. It
// records no audit entry.
func ReadSingle[I ID, T any](ctx context.Context, env Env, c SingleCall[I, T]) (T, error) {
	id := c.ID.Runtime()
	return read(ctx, env, func(ctx context.Context, tx pgx.Tx) error { return env.Gate.Single(ctx, tx, c.Op, id) }, c.Body)
}

// ReadGlobal runs a read of the entity as a whole, like ReadSingle.
func ReadGlobal[T any](ctx context.Context, env Env, op rbac.GlobalOp, body Body[T]) (T, error) {
	return read(ctx, env, func(ctx context.Context, tx pgx.Tx) error { return env.Gate.Global(ctx, tx, op) }, body)
}

// ReadPublic runs a read open to every authenticated user, like ReadSingle.
func ReadPublic[T any](ctx context.Context, env Env, op rbac.PublicOp, body Body[T]) (T, error) {
	return read(ctx, env, func(ctx context.Context, _ pgx.Tx) error { return env.Gate.Public(ctx, op) }, body)
}

func read[T any](ctx context.Context, env Env, gate func(ctx context.Context, tx pgx.Tx) error, body Body[T]) (T, error) {
	return postgres.InTxValue(ctx, env.Pool, func(tx pgx.Tx) (T, error) {
		if err := gate(ctx, tx); err != nil {
			var zero T
			return zero, err
		}
		return body(ctx, tx)
	})
}
