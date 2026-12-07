package domainstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/postgres"
	"github.com/lablup/backend.ai/internal/store/postgres/audit"
)

// step is one operation on one domain, or on the entity as a whole.
type step[T any] struct {
	op rbac.Operation
	// targets are the entities the audit record names. A create learns its target from
	// the result: targetsOf names it.
	targets   []entity.RuntimeID
	targetsOf func(T) []entity.RuntimeID
	// gate decides the operation. An error of it is a refusal.
	gate func(ctx context.Context, tx pgx.Tx) error
	// body reads, calls the rules and writes. An error of it is a failure.
	body func(ctx context.Context, tx pgx.Tx) (T, error)
}

// attempted is how a step ended.
type attempted[T any] struct {
	value  T
	result audit.Result
	err    error
}

// run runs the step as one transaction: the gate, the body, then the audit record of how
// it ended. The gate and the body run in a savepoint, so a refusal or a failure leaves
// no write of the body and the audit record still commits. The error of the step is
// returned after the commit.
func run[T any](ctx context.Context, s *Store, st step[T]) (T, error) {
	var stepErr error
	value, err := postgres.InTxValue(ctx, s.pool, func(tx pgx.Tx) (T, error) {
		a := attempt(ctx, tx, st)
		targets := st.targets
		if a.err == nil && st.targetsOf != nil {
			targets = append(targets, st.targetsOf(a.value)...)
		}
		entry := audit.Entry{Operation: st.op, Targets: targets, Result: a.result, Err: a.err}
		if err := s.audit.Record(ctx, tx, entry); err != nil {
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

// read runs a read as one transaction: the gate, then the body. It records no audit entry.
func read[T any](ctx context.Context, s *Store, st step[T]) (T, error) {
	return postgres.InTxValue(ctx, s.pool, func(tx pgx.Tx) (T, error) {
		if err := st.gate(ctx, tx); err != nil {
			var zero T
			return zero, err
		}
		return st.body(ctx, tx)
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
