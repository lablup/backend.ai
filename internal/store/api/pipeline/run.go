package pipeline

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
)

// successDescription is the description of a record of an operation that succeeded.
const successDescription = "Success"

// run is what the records of one run of an operation share: the run id, the actor, the
// request and the operation. A bulk run has one entry per item and all of them take it.
type run struct {
	op        rbac.Operation
	kind      audit.ActionKind
	actionID  uuid.UUID
	actor     requestctx.Actor
	requestID string
	clientIP  netip.Addr
}

// begin starts a run. A context without an acting user is Unauthorized and leaves no record.
// A context that carries no request id or client address (the middleware did not run) is
// an error, so no write goes unrecorded.
func begin(ctx context.Context, op rbac.Operation, kind audit.ActionKind) (run, error) {
	a, err := userActor(ctx, op)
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
	return run{op: op, kind: kind, actionID: actionID, actor: a, requestID: requestID, clientIP: clientIP}, nil
}

// userActor returns the actor of ctx, or the Unauthorized error when it has no acting user
// (no actor, the worker, or no role).
func userActor(ctx context.Context, op rbac.Operation) (requestctx.Actor, error) {
	a, ok := requestctx.ActorFrom(ctx)
	if _, acting := requestctx.ActingUser(ctx); !ok || !acting {
		return requestctx.Actor{}, errcode.NewEntity(op.EntityType, op.CodeOperation, errcode.Unauthorized)
	}
	return a, nil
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

// entry builds the audit entry of an outcome.
func (r run) entry(o outcome, targets, scopes []entity.RuntimeID) audit.Entry {
	return audit.Entry{
		Operation:   r.op,
		Kind:        r.kind,
		ActionID:    r.actionID,
		StartedAt:   o.started,
		Duration:    o.took,
		Requester:   r.actor.Requester.ID,
		ActedAs:     r.actor.ActedAs.ID,
		RequestID:   r.requestID,
		ClientIP:    r.clientIP,
		Targets:     targets,
		Scopes:      scopes,
		Result:      o.result,
		Err:         o.err,
		Description: describe(o),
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
	var r refusal
	if errors.Is(err, errcode.Forbidden) || errors.As(err, &r) {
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

// unresolvable maps the refusal of a read and the miss of its entity to one error, so the
// answer does not tell whether the entity exists. A superadmin gets every error as it is.
// Another error is returned as it is as well.
func unresolvable(u requestctx.ActorUser, op rbac.Operation, err error) error {
	if u.Role == rbac.Superadmin {
		return err
	}
	if errors.Is(err, errcode.NotFound) || errors.Is(err, errcode.Forbidden) {
		return invalidInput(op, "cannot resolve the given "+string(op.EntityType)+" key")
	}
	return err
}

// hasDuplicate reports whether an item is in the list twice.
func hasDuplicate[K comparable](items []K) bool {
	seen := make(map[K]struct{}, len(items))
	for _, item := range items {
		if _, ok := seen[item]; ok {
			return true
		}
		seen[item] = struct{}{}
	}
	return false
}

// sortedUnique returns the ids sorted, each once.
func sortedUnique(ids []entity.RuntimeID) []entity.RuntimeID {
	return slices.Compact(slices.SortedFunc(slices.Values(ids), compareRuntimeID))
}

func compareRuntimeID(a, b entity.RuntimeID) int {
	if c := cmp.Compare(a.Type, b.Type); c != 0 {
		return c
	}
	return bytes.Compare(a.UUID[:], b.UUID[:])
}
