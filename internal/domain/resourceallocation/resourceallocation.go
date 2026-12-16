package resourceallocation

import (
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// MaxScopes is the number of sessions or scopes one scoped request names.
const MaxScopes = 100

// Type is the entity type of a resource allocation.
func Type() entity.Type { return entity.ResourceAllocationKind{}.FieldType() }

// Allocation is the quantity one kernel requested, held, reserved and used of one resource
// slot. The quantities are decimal texts.
type Allocation struct {
	ID            entity.ResourceAllocationID
	KernelID      entity.KernelID
	SlotName      string
	Requested     string
	Prereserved   string
	Reserved      string
	Used          *string
	PrereservedAt *time.Time
	ReservedAt    *time.Time
	UsedAt        *time.Time
	FreedAt       *time.Time
	CreatedAt     time.Time
}

// Filter is the filter of the resource allocation search. The conditions that are set apply
// together. ResourceGroupID is the resource group of the session of the kernel.
type Filter struct {
	ID              *query.UUIDFilter
	KernelID        *query.UUIDFilter
	ResourceGroupID *query.UUIDFilter
	SlotName        *query.StringFilter
	Requested       *query.DecimalFilter
	Used            *query.DecimalFilter
	FreedAt         *query.TimeFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// OrderField is a field the resource allocation search sorts by.
type OrderField int

// The order fields.
const (
	OrderCreatedAt OrderField = iota
	OrderSlotName
	OrderRequested
	OrderUsed
)

// SearchInput is the input of a resource allocation search.
type SearchInput struct {
	Filter Filter
	Order  []query.Order[OrderField]
	Page   query.Page
	Skip   query.Skip
}

// ScopedSearchInput is the search within sessions.
type ScopedSearchInput struct {
	Sessions []entity.SessionID
	SearchInput
}

// GroupField is a field the aggregate groups by.
type GroupField int

// The group fields.
const (
	GroupSlotName GroupField = iota
)

// Measure is the column an aggregate measures.
type Measure int

// The measures, in the order of the values of an aggregate.
const (
	MeasureRequested Measure = iota
	MeasureReserved
	MeasureUsed
)

// AggregatePart is the part of a group an aggregate orders by: a group field, the count, or a
// measure with min, max or sum.
type AggregatePart struct {
	// Group is the group field; set when Count is false and Measure is nil.
	Group *GroupField
	Count bool
	// Measure and By name a measure part.
	Measure *Measure
	By      query.AggregateBy
}

// AggregateInput is the input of the aggregate.
type AggregateInput struct {
	Filter  Filter
	GroupBy []query.Group[GroupField]
	Order   []query.Order[AggregatePart]
	Limit   *int
}

// AggregateScope names the session, user, project or domain a scoped aggregate answers for.
// Set one.
type AggregateScope struct {
	Session *entity.SessionID
	User    *entity.UserID
	Project *entity.ProjectID
	Domain  *entity.DomainID
}

// Validate checks that one field is set.
func (s AggregateScope) Validate() error {
	n := 0
	for _, set := range []bool{s.Session != nil, s.User != nil, s.Project != nil, s.Domain != nil} {
		if set {
			n++
		}
	}
	if n != 1 {
		return Invalid(errcode.Search, "a scope names a session, a user, a project or a domain")
	}
	return nil
}

// ScopedAggregateInput is the input of the scoped aggregate: one entry for each scope.
type ScopedAggregateInput struct {
	Scopes []AggregateScope
	AggregateInput
}

// ScopedAggregate is the answer for one scope. Err is the reason the scope could not be
// answered, and Result is empty then.
type ScopedAggregate struct {
	Scope  AggregateScope
	Err    error
	Result query.AggregateResult
}

// Invalid is the invalid input error of a resource allocation operation.
func Invalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
}
