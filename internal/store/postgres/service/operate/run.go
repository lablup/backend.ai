package operate

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/postgres"
	"github.com/lablup/backend.ai/internal/store/postgres/audit"
	"github.com/lablup/backend.ai/internal/store/postgres/graph"
	"github.com/lablup/backend.ai/internal/store/postgres/writepos"
)

// successDescription is the description of a record of an operation that succeeded.
const successDescription = "Success"

// run is what the records of one run of an operation share: the run id, the actor, the
// request and the operation. A bulk run has one entry per item and all of them take it.
type run struct {
	op        rbac.Operation
	kind      audit.ActionKind
	actionID  uuid.UUID
	actor     entity.UserID
	requestID string
	clientIP  netip.Addr
}

// begin starts a run. A context without a principal is Unauthorized and leaves no record.
// A context that carries no request id or client address (the middleware did not run) is
// an error, so no write goes unrecorded.
func begin(ctx context.Context, op rbac.Operation, kind audit.ActionKind) (run, error) {
	p, err := principal(ctx, op)
	if err != nil {
		return run{}, err
	}
	requestID, ok := requestctx.RequestIDFrom(ctx)
	if !ok {
		return run{}, auditError("the request has no request id")
	}
	clientIP, ok := requestctx.ClientIPFrom(ctx)
	if !ok {
		return run{}, auditError("the request has no client address")
	}
	actionID, err := uuid.NewV7()
	if err != nil {
		return run{}, fmt.Errorf("make the action id: %w", err)
	}
	return run{op: op, kind: kind, actionID: actionID, actor: p.UserID, requestID: requestID, clientIP: clientIP}, nil
}

// principal returns the principal of ctx, or the Unauthorized error when there is none.
func principal(ctx context.Context, op rbac.Operation) (rbac.Principal, error) {
	p, ok := rbac.PrincipalFrom(ctx)
	if !ok || p.Role == rbac.RoleUnknown {
		return rbac.Principal{}, errcode.NewEntity(op.EntityType, op.CodeOperation, errcode.Unauthorized)
	}
	return p, nil
}

func auditError(msg string) error {
	return errcode.NewSystem("audit", errcode.Create, errcode.Internal).WithMsg(msg)
}

// outcome is how a step or an item ended, and when.
type outcome struct {
	result  audit.Result
	err     error
	started time.Time
	took    time.Duration
}

// entry builds the audit entry of an outcome. note is added to the description.
func (r run) entry(o outcome, targets, scopes []entity.RuntimeID, note string) audit.Entry {
	return audit.Entry{
		Operation:   r.op,
		Kind:        r.kind,
		ActionID:    r.actionID,
		StartedAt:   o.started,
		Duration:    o.took,
		Actor:       r.actor,
		RequestID:   r.requestID,
		ClientIP:    r.clientIP,
		Targets:     targets,
		Scopes:      scopes,
		Result:      o.result,
		Err:         o.err,
		Description: describe(o) + note,
	}
}

// describe is what the record says of how an operation ended: the error code and message
// of an errcode error, or the type of any other error, as it can carry SQL and addresses.
func describe(o outcome) string {
	if o.err == nil {
		return successDescription
	}
	var e *errcode.Error
	if errors.As(o.err, &e) {
		if e.Msg != "" {
			return e.Code() + ": " + e.Msg
		}
		return e.Code()
	}
	return fmt.Sprintf("%T", o.err)
}

// resultOfGate is how an operation ended when its gate returned err: only a refusal is a
// refusal, as in the Python manager; any other error of the decision is a failure.
func resultOfGate(err error) audit.Result {
	if errors.Is(err, errcode.Forbidden) {
		return audit.Refused
	}
	return audit.Failed
}

func forbidden(op rbac.Operation) error {
	return errcode.NewEntity(op.EntityType, op.CodeOperation, errcode.Forbidden)
}

func invalidInput(op rbac.Operation, msg string) error {
	return errcode.NewEntity(op.EntityType, op.CodeOperation, errcode.InvalidInput).WithMsg(msg)
}

// step is one operation as the runner sees it.
type step[T any] struct {
	targets []entity.RuntimeID
	scopes  []entity.RuntimeID
	// targetsOf names the entities of the entry from the result, as a create learns its
	// target from it; it may be nil.
	targetsOf func(T) []entity.RuntimeID
	// prepare finds the targets in the transaction, outside the savepoint, before the gate;
	// it may be nil. An error of it is returned without an entry.
	prepare func(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error)
	// gate decides the operation on the targets.
	gate func(ctx context.Context, tx pgx.Tx, targets []entity.RuntimeID) error
	body Body[T]
	// note is added to the description of the entry.
	note string
}

// attempted is how a step ended.
type attempted[T any] struct {
	outcome
	value T
	// graphChanged is true when the body changed who holds a permission.
	graphChanged bool
}

// write runs the step as one transaction: the gate, the body, then the audit entry of how
// it ended. The gate and the body run in a savepoint, so a refusal or a failure leaves no
// write of the body and the audit entry still commits. The error of the step is returned
// after the commit. A failure to record the entry rolls back everything and is returned.
// After the commit, the write position of the actor is recorded.
func write[T any](ctx context.Context, env Env, r run, st step[T]) (T, error) {
	var stepErr error
	var changed bool
	value, err := postgres.InTxValue(ctx, env.Pools.Primary(), func(tx pgx.Tx) (T, error) {
		var zero T
		targets := st.targets
		if st.prepare != nil {
			found, err := st.prepare(ctx, tx)
			if err != nil {
				return zero, err
			}
			targets = found
		}
		a := attempt(ctx, tx, st, targets)
		if a.err == nil && st.targetsOf != nil {
			targets = slices.Concat(targets, st.targetsOf(a.value))
		}
		if err := env.Audit.Record(ctx, tx, r.entry(a.outcome, targets, st.scopes, st.note)); err != nil {
			return zero, err
		}
		stepErr, changed = a.err, a.graphChanged
		return a.value, nil
	})
	if err != nil {
		var zero T
		return zero, err
	}
	env.Positions.Record(ctx, env.Pools.Primary(), writepos.Written{User: r.actor, Permission: changed})
	return value, stepErr
}

func attempt[T any](ctx context.Context, tx pgx.Tx, st step[T], targets []entity.RuntimeID) attempted[T] {
	a := attempted[T]{outcome: outcome{result: audit.Failed, started: time.Now()}}
	bodyCtx, mark := graph.WithChangeMark(ctx)
	a.err = pgx.BeginFunc(ctx, tx, func(sp pgx.Tx) error {
		if err := st.gate(bodyCtx, sp, targets); err != nil {
			a.result = resultOfGate(err)
			return err
		}
		v, err := st.body(bodyCtx, sp)
		if err != nil {
			return err
		}
		a.value = v
		a.result = audit.Succeeded
		return nil
	})
	a.took = time.Since(a.started)
	if a.err != nil {
		// The savepoint did not release: nothing of the body stays.
		var zero T
		a.value = zero
		if a.result == audit.Succeeded {
			a.result = audit.Failed
		}
		return a
	}
	a.graphChanged = mark.Changed()
	return a
}

// attemptItem runs the body of one item of a bulk run in a savepoint.
func attemptItem[K, T any](ctx context.Context, tx pgx.Tx, apply func(context.Context, pgx.Tx, K) (T, error), id K) attempted[T] {
	a := attempted[T]{outcome: outcome{result: audit.Failed, started: time.Now()}}
	bodyCtx, mark := graph.WithChangeMark(ctx)
	a.err = pgx.BeginFunc(ctx, tx, func(sp pgx.Tx) error {
		v, err := apply(bodyCtx, sp, id)
		if err != nil {
			return err
		}
		a.value = v
		a.result = audit.Succeeded
		return nil
	})
	a.took = time.Since(a.started)
	if a.err != nil {
		var zero T
		a.value, a.result = zero, audit.Failed
		return a
	}
	a.graphChanged = mark.Changed()
	return a
}
