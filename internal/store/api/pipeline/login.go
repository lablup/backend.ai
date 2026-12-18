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
	"github.com/lablup/backend.ai/internal/store/api/pipeline/checktx"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// LoginWriter is a write of the login path: the caller has no acting user and proves itself with
// the identity a login method plugin verified, so there is no gate decision. The body decides
// which user the login is about.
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
	// Audit is the entry of a change the login made to the entities, such as a user it created.
	// Nil records none.
	Audit *LoginAudit
}

// LoginAudit is the audit entry of a login write. The requester and the user it acted as are the
// user of the record: the login is what made the change.
type LoginAudit struct {
	Operation rbac.Operation
	Kind      audit.ActionKind
	Targets   []entity.RuntimeID
	Scopes    []entity.RuntimeID
	// Detail ends the description of the entry, as ` (<detail>)`.
	Detail string
}

// WriteAsLogin runs one write of the login path as one READ COMMITTED transaction on the primary:
// the actor of the context is the worker (as for the history rows), the body runs, then the audit
// entry of the record is written in the same transaction. After the commit it records the write
// position of the user of the record, and the permission position when the body changed the
// permission graph. An entry needs the request id and the client address in the context.
func WriteAsLogin[T any](ctx context.Context, env Env, w LoginWriter[T]) (T, error) {
	var zero T
	if checktx.Active(ctx) {
		return zero, checktx.Err()
	}
	ctx = requestctx.WithActor(ctx, requestctx.WorkerActor())
	bodyCtx, mark := graph.WithChangeMark(ctx)
	var value T
	var rec LoginRecord
	started := time.Now()
	err := pgx.BeginTxFunc(ctx, env.Pools.Primary(), pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		v, err := w.Write(bodyCtx, tx)
		if err != nil {
			return err
		}
		value, rec = v, w.Record(v)
		if rec.Audit == nil {
			return nil
		}
		return loginEntry{env: env, tx: tx, started: started}.record(ctx, rec)
	})
	if err != nil {
		return zero, err
	}
	env.Positions.Record(ctx, env.Pools.Primary(), writepos.Written{User: rec.User, Permission: mark.Changed()})
	return value, nil
}

// loginEntry writes the audit entry of a login write.
type loginEntry struct {
	env     Env
	tx      pgx.Tx
	started time.Time
}

func (l loginEntry) record(ctx context.Context, rec LoginRecord) error {
	if rec.User.IsZero() {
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
	actionID, err := uuid.NewV7()
	if err != nil {
		return fmt.Errorf("make the action id: %w", err)
	}
	a := rec.Audit
	description := successDescription
	if a.Detail != "" {
		description += " (" + a.Detail + ")"
	}
	return l.env.Audit.Record(ctx, l.tx, audit.Entry{
		Operation: a.Operation, Kind: a.Kind, ActionID: actionID, StartedAt: l.started, Duration: time.Since(l.started),
		Requester: rec.User, ActedAs: rec.User, RequestID: requestID, ClientIP: clientIP,
		Targets: a.Targets, Scopes: a.Scopes, Result: audit.Succeeded, Description: description,
	})
}
