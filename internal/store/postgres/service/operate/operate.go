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
)

// Env is what the operations run with.
type Env struct {
	Pool  *pgxpool.Pool
	Gate  *rbacstore.Gate
	Audit audit.Recorder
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

// step is one operation as the runner sees it.
type step[T any] struct {
	op        rbac.Operation
	targets   []entity.RuntimeID
	targetsOf func(T) []entity.RuntimeID
	// gate decides the operation. An error of it is a refusal.
	gate func(ctx context.Context, tx pgx.Tx) error
	body Body[T]
}

// attempted is how a step ended.
type attempted[T any] struct {
	value  T
	result audit.Result
	err    error
}

// Single runs the operation on one entity: the gate, the body and one audit entry, as
// one transaction. The error of the gate or the body is returned after the commit.
func Single[I ID, T any](ctx context.Context, env Env, c SingleCall[I, T]) (T, error) {
	id := c.ID.Runtime()
	return write(ctx, env, step[T]{
		op:      c.Op.Operation,
		targets: []entity.RuntimeID{id},
		gate:    func(ctx context.Context, tx pgx.Tx) error { return env.Gate.Single(ctx, tx, c.Op, id) },
		body:    c.Body,
	})
}

// Global runs the operation on the entity as a whole, like Single.
func Global[T any](ctx context.Context, env Env, c GlobalCall[T]) (T, error) {
	return write(ctx, env, step[T]{
		op:        c.Op.Operation,
		targetsOf: c.TargetsOf,
		gate:      func(ctx context.Context, tx pgx.Tx) error { return env.Gate.Global(ctx, tx, c.Op) },
		body:      c.Body,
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

// write runs the step as one transaction: the gate, the body, then the audit entry of how
// it ended. The gate and the body run in a savepoint, so a refusal or a failure leaves no
// write of the body and the audit entry still commits. The error of the step is returned
// after the commit.
func write[T any](ctx context.Context, env Env, st step[T]) (T, error) {
	var stepErr error
	value, err := postgres.InTxValue(ctx, env.Pool, func(tx pgx.Tx) (T, error) {
		a := attempt(ctx, tx, st)
		targets := st.targets
		if a.err == nil && st.targetsOf != nil {
			targets = append(targets, st.targetsOf(a.value)...)
		}
		entry := audit.Entry{Operation: st.op, Targets: targets, Result: a.result, Err: a.err}
		if err := env.Audit.Record(ctx, tx, entry); err != nil {
			var zero T
			return zero, err
		}
		stepErr = a.err
		return a.value, nil
	})
	if err != nil {
		var zero T
		return zero, err
	}
	return value, stepErr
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

func attempt[T any](ctx context.Context, tx pgx.Tx, st step[T]) attempted[T] {
	a := attempted[T]{result: audit.Failed}
	a.err = pgx.BeginFunc(ctx, tx, func(sp pgx.Tx) error {
		if err := st.gate(ctx, sp); err != nil {
			a.result = audit.Refused
			return err
		}
		v, err := st.body(ctx, sp)
		if err != nil {
			return err
		}
		a.value = v
		a.result = audit.Succeeded
		return nil
	})
	if a.err != nil && a.result == audit.Succeeded {
		// The savepoint did not release: nothing of the body stays.
		var zero T
		a.value, a.result = zero, audit.Failed
	}
	return a
}
