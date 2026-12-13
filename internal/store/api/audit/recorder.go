package audit

import (
	"context"
	"net/netip"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// Result is how an operation ended.
type Result int

// The results.
const (
	Succeeded Result = iota
	Refused
	Failed
)

// ActionKind is the shape of an operation, the action_kind of the record.
type ActionKind string

// The action kinds.
const (
	KindSingleEntity ActionKind = "single_entity"
	KindBulk         ActionKind = "bulk"
	KindScope        ActionKind = "scope"
	KindRelation     ActionKind = "relation"
	KindMembership   ActionKind = "membership"
	KindGlobal       ActionKind = "global"
)

// Entry is one operation to record.
type Entry struct {
	// Operation names the operation. Operation.ActionName is the action_name of the record.
	Operation rbac.Operation
	Kind      ActionKind
	// ActionID is the id of the run, one per run. The entries of a bulk run share it.
	ActionID  uuid.UUID
	StartedAt time.Time
	Duration  time.Duration
	// Requester is the user who sent the request (triggered_by) and ActedAs the user it ran
	// as (acted_as).
	Requester entity.UserID
	ActedAs   entity.UserID
	RequestID string
	ClientIP  netip.Addr
	// Targets are the entities the operation named or reached: one record each.
	Targets []entity.RuntimeID
	// Scopes are the scopes the operation covered: every record names them.
	Scopes []entity.RuntimeID
	Result Result
	// Err is the error of a refused or failed operation.
	Err error
	// Description is how the operation ended, as the record shows it.
	Description string
}

// Recorder records an operation, whether it succeeded, was refused or failed. An entity
// store method calls it with its transaction, so the audit rows commit with the operation.
type Recorder interface {
	Record(ctx context.Context, tx pgx.Tx, e Entry) error
}
