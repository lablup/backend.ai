package pipeline

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// LoginWriter is a write of the login path: the caller has no acting user and proves itself with
// the identity a login method plugin verified, so there is no gate decision. The body decides
// which user the login is about. A login that must commit although it fails returns the failure
// as a value of T, not as an error: an error rolls the transaction back.
type LoginWriter[T any] interface {
	// Write runs in a read-write transaction with the worker as the actor. An error rolls the
	// transaction back and leaves no entry.
	Write(ctx context.Context, tx pgx.Tx) (T, error)
	// Record says what the write of v changed.
	Record(v T) LoginRecord
}

// LoginRecord is what a committed login write is about.
type LoginRecord struct {
	// User is the user the login is about. Its write position moves after the commit. The zero
	// value moves none.
	User entity.UserID
	// Audits are the entries of the changes the login made to the entities, one for each change
	// (a user it created, an identity it linked, a membership it added or removed). A login that
	// changed none has no entry and records the write position only.
	Audits []LoginAudit
}

// LoginAudit is the audit entry of one change of a login write. The requester and the user it
// acted as are the user of the record: the login is what made the change.
type LoginAudit struct {
	Operation rbac.Operation
	Kind      audit.ActionKind
	Targets   []entity.RuntimeID
	Scopes    []entity.RuntimeID
	// Detail ends the description of the entry, as ` (<detail>)`.
	Detail string
}

// WriteAsLogin runs one write of the login path with the steps position, tx, body, audit: the
// actor of the context is the worker (as for the history rows), the body runs in a READ COMMITTED
// transaction on the primary, then the audit entries of the record are written in the same
// transaction. After the commit it records the write position of the user of the record, and the
// permission position when the body changed the permission graph. An entry needs the request id
// and the client address in the context.
func WriteAsLogin[T any](ctx context.Context, env Env, w LoginWriter[T]) (T, error) {
	body := &loginBody[T]{w: w}
	c := &call{env: env}
	steps := chain{loginPosition{}, writeTx{}, body, loginAudit{}}
	if err := steps.run(requestctx.WithActor(ctx, requestctx.WorkerActor()), c); err != nil {
		var zero T
		return zero, err
	}
	return body.value, nil
}

// loginPosition records the write position of the user of the login after the commit, and the
// permission position when a body changed the permission graph.
type loginPosition struct{}

func (loginPosition) around(ctx context.Context, c *call, next chain) error {
	if err := next.run(ctx, c); err != nil {
		return err
	}
	c.env.Positions.Record(ctx, c.env.Pools.Primary(), writepos.Written{User: c.login.User, Permission: c.changed})
	return nil
}

// loginBody runs the body of a LoginWriter and keeps what it says it changed.
type loginBody[T any] struct {
	w     LoginWriter[T]
	value T
}

func (s *loginBody[T]) around(ctx context.Context, c *call, next chain) error {
	bodyCtx, mark := graph.WithChangeMark(ctx)
	started := time.Now()
	v, err := s.w.Write(bodyCtx, c.tx)
	if err != nil {
		return err
	}
	s.value = v
	c.login = s.w.Record(v)
	c.changed = mark.Changed()
	c.loginStarted = started
	return next.run(ctx, c)
}

// loginAudit writes the audit entries of the record in the transaction of the body.
type loginAudit struct{}

func (loginAudit) around(ctx context.Context, c *call, next chain) error {
	if len(c.login.Audits) == 0 {
		return next.run(ctx, c)
	}
	if c.login.User.IsZero() {
		return auditError("the login entry has no user")
	}
	requestID, ok := requestctx.RequestIDFrom(ctx)
	if !ok {
		return auditError("the request has no request id")
	}
	clientIP, ok := requestctx.ClientIPFrom(ctx)
	if !ok {
		return auditError("the request has no client address")
	}
	for _, a := range c.login.Audits {
		actionID, err := uuid.NewV7()
		if err != nil {
			return fmt.Errorf("make the action id: %w", err)
		}
		description := successDescription
		if a.Detail != "" {
			description += " (" + a.Detail + ")"
		}
		err = c.env.Audit.Record(ctx, c.tx, audit.Entry{
			Operation: a.Operation, Kind: a.Kind, ActionID: actionID, StartedAt: c.loginStarted, Duration: time.Since(c.loginStarted),
			Requester: c.login.User, ActedAs: c.login.User, RequestID: requestID, ClientIP: clientIP,
			Targets: a.Targets, Scopes: a.Scopes, Result: audit.Succeeded, Description: description,
		})
		if err != nil {
			return err
		}
	}
	return next.run(ctx, c)
}
