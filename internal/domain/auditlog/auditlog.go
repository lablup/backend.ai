package auditlog

import (
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// MaxScopes is the number of scopes of a record the read returns at most.
const MaxScopes = 100

// ActionKind is the shape of the action a record belongs to.
type ActionKind string

// The action kinds.
const (
	KindSingleEntity ActionKind = "single_entity"
	KindBulk         ActionKind = "bulk"
	KindScope        ActionKind = "scope"
	KindRelation     ActionKind = "relation"
	KindGlobal       ActionKind = "global"
	KindMembership   ActionKind = "membership"
)

// Operation is what the action did.
type Operation string

// The operations.
const (
	OperationCreate  Operation = "create"
	OperationGet     Operation = "get"
	OperationSearch  Operation = "search"
	OperationUpdate  Operation = "update"
	OperationDelete  Operation = "delete"
	OperationRestore Operation = "restore"
	OperationPurge   Operation = "purge"
)

// Status is how the action ended.
type Status string

// The statuses.
const (
	StatusSuccess Status = "success"
	StatusDenied  Status = "denied"
	StatusError   Status = "error"
)

// Scope is a scope a record was written in.
type Scope struct {
	Type entity.Type
	ID   uuid.UUID
}

// Record is a row of audit_logs as the layers exchange it. The target is named by its type
// and id and has no foreign key, so the record stays when the target is purged.
type Record struct {
	ID          entity.AuditLogID
	ActionID    uuid.UUID
	ActionKind  *ActionKind
	ActionName  string
	Operation   Operation
	EntityType  *string
	EntityID    *uuid.UUID
	Status      Status
	Description string
	TriggeredBy *uuid.UUID
	ActedAs     *uuid.UUID
	RequestID   *string
	// ClientIP is the address after the masking policy of the audit logs, applied at read until
	// the audit writer masks at write; nil when none is left.
	ClientIP *string
	// Duration is nil when the action recorded none.
	Duration  *time.Duration
	CreatedAt time.Time
	// Scopes are at most MaxScopes scopes of the record.
	Scopes []Scope
}

// Item is a record with the cursor of its position in the order of the search.
type Item struct {
	Record Record
	Cursor string
}

// CursorPage is one page of a cursor search. There is no total count.
type CursorPage struct {
	Items []Item
	// HasNext tells that a record follows the page.
	HasNext bool
}

// Type is the type of a record, the one of its errors and of the global read.
func Type() entity.Type { return entity.AuditLogKind{}.FieldType() }

// Filter is the filter of the searches. The conditions that are set apply together, and And,
// Or and Not nest filters.
type Filter struct {
	EntityType  *query.StringFilter
	EntityID    *query.UUIDFilter
	ActionID    *query.UUIDFilter
	ActionKind  *query.EnumFilter[ActionKind]
	ActionName  *query.StringFilter
	Operation   *query.EnumFilter[Operation]
	Status      *query.EnumFilter[Status]
	TriggeredBy *query.UUIDFilter
	ActedAs     *query.UUIDFilter
	RequestID   *query.StringFilter
	CreatedAt   *query.TimeFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// Target names what a scoped read is about: an entity, or the user who requested the records.
// Exactly one of Entity and User is set.
type Target struct {
	Entity *entity.RuntimeID
	User   *entity.UserID
}

// Runtime returns the entity whose READ the target needs: the entity, or the user.
func (t Target) Runtime() entity.RuntimeID {
	if t.Entity != nil {
		return *t.Entity
	}
	return t.User.Runtime()
}

// ScopedTarget returns the one target of the scopes of a scoped read, or InvalidInput.
func ScopedTarget(scopes []Target) (Target, error) {
	if len(scopes) != 1 {
		return Target{}, errcode.NewEntity(Type(), errcode.Search, errcode.InvalidInput).WithMsg("a scoped read takes one target")
	}
	return scopes[0], scopes[0].Validate()
}

// Validate checks that the target names exactly one thing, and an entity names its type.
func (t Target) Validate() error {
	switch {
	case (t.Entity == nil) == (t.User == nil):
		return errcode.NewEntity(Type(), errcode.Search, errcode.InvalidInput).WithMsg("the target is an entity or a user")
	case t.Entity != nil && t.Entity.Type == "":
		return errcode.NewEntity(Type(), errcode.Search, errcode.InvalidInput).WithMsg("an entity type is required")
	}
	return nil
}

// SearchInput is the input of the offset searches. The order is fixed to created_at
// descending, then id descending.
type SearchInput struct {
	Filter Filter
	Page   query.Page
	// Skip leaves out the count or the records the caller does not read.
	Skip query.Skip
}

// OffsetPage returns Page.
func (in SearchInput) OffsetPage() query.Page { return in.Page }

// CursorSearchInput is the input of the cursor searches.
type CursorSearchInput struct {
	Filter Filter
	// After is the cursor of the last record of the previous page; nil starts from the newest.
	After *string
	// Limit is the page size; nil is query.DefaultLimit.
	Limit *int
	Skip  query.Skip
}

// CursorAfter returns After.
func (in CursorSearchInput) CursorAfter() *string { return in.After }

const searchAction = "search_audit_logs"

// SearchOperation is the global READ of the records.
func SearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: rbac.Operation{
		EntityType: Type(), Permission: rbac.PermissionRead, ActionName: searchAction, CodeOperation: errcode.Search,
	}}
}

// ScopedSearchOperation is the READ of the target of type typ, the owner of the records it reads.
func ScopedSearchOperation(typ entity.Type) rbac.SingleOp {
	return rbac.SingleOp{Operation: rbac.Operation{
		EntityType: typ, Permission: rbac.PermissionRead, ActionName: searchAction, CodeOperation: errcode.Search,
	}}
}

// ScopeSearchOperation is the READ of one candidate owner of a record, for the scope search of
// the record: the entity it is about, a scope it recorded or the user who triggered it.
func ScopeSearchOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: rbac.Operation{
		EntityType: Type(), Permission: rbac.PermissionRead, ActionName: "search_audit_log_scopes", CodeOperation: errcode.Search,
	}}
}

// AggregateOperation is the global READ of the records for an aggregate.
func AggregateOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: rbac.Operation{
		EntityType: Type(), Permission: rbac.PermissionRead, ActionName: "aggregate_audit_logs", CodeOperation: errcode.Search,
	}}
}
