package session

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Filter is the filter of the session search. The conditions that are set apply together, and
// And, Or and Not nest filters. The number conditions (tier, priority, clusterSize,
// batchTimeoutSec) are not part of it: the query package has no number filter.
type Filter struct {
	EntityID          *query.UUIDFilter
	Name              *query.StringFilter
	Kind              *query.EnumFilter[Kind]
	IsPreemptible     *bool
	Tag               *query.StringFilter
	State             *query.EnumFilter[State]
	DesiredState      *query.EnumFilter[DesiredState]
	Result            *query.EnumFilter[Result]
	NetworkType       *query.EnumFilter[NetworkType]
	NetworkID         *query.UUIDFilter
	ProjectID         *query.UUIDFilter
	UserID            *query.UUIDFilter
	ResourceGroupID   *query.UUIDFilter
	SessionGroupID    *query.UUIDFilter
	ReplicaID         *query.UUIDFilter
	RequestedStartsAt *query.TimeFilter
	StartedAt         *query.TimeFilter
	TerminatedAt      *query.TimeFilter
	CreatedAt         *query.TimeFilter
	UpdatedAt         *query.TimeFilter
	Tier              *query.IntFilter
	Priority          *query.IntFilter
	ClusterSize       *query.IntFilter
	BatchTimeoutSec   *query.IntFilter
	Labels            *query.EntityLabelRelationFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// OrderField is a field the session search sorts by.
type OrderField int

// The order fields.
const (
	OrderCreatedAt OrderField = iota
	OrderUpdatedAt
	OrderName
	OrderTier
	OrderPriority
	OrderState
	OrderStartedAt
	OrderTerminatedAt
	OrderRequestedStartsAt
)

// SearchInput is the input of a session search.
type SearchInput struct {
	Filter Filter
	// Order is the list of order keys, the first key first. Nil is created_at descending.
	Order []query.Order[OrderField]
	Page  query.Page
	// Skip leaves out the parts of the answer the caller does not read.
	Skip query.Skip
}

// OffsetPage returns Page.
func (in SearchInput) OffsetPage() query.Page { return in.Page }

// ScopeKind is the kind of a scope of a session search.
type ScopeKind int

// The scope kinds a session search takes.
const (
	ScopeProject ScopeKind = iota
	ScopeUser
)

// Scope is a project or a user the search is limited to.
type Scope struct {
	Kind ScopeKind
	ID   entity.RuntimeID
}

// Runtime returns the entity id of the scope.
func (s Scope) Runtime() entity.RuntimeID { return s.ID }

// ProjectScope returns the scope of a project.
func ProjectScope(id entity.ProjectID) Scope { return Scope{Kind: ScopeProject, ID: id.Runtime()} }

// UserScope returns the scope of a user.
func UserScope(id entity.UserID) Scope { return Scope{Kind: ScopeUser, ID: id.Runtime()} }

// NotSupported is the error of a request the API does not answer yet.
func NotSupported(op errcode.Operation, what string) error {
	return errcode.NewEntity(Type(), op, errcode.NotImplemented).WithMsg(what + " is not supported yet")
}

// GroupField is a field the session aggregate groups by.
type GroupField int

// The group fields.
const (
	GroupState GroupField = iota
	GroupKind
	GroupResourceGroup
	GroupProject
)

// AggregatePart is the part of a group an aggregate orders by.
type AggregatePart int

// The parts an aggregate orders by.
const (
	PartState AggregatePart = iota
	PartKind
	PartResourceGroup
	PartProject
	PartCount
)

// AggregateInput is the input of an aggregate.
type AggregateInput struct {
	Filter  Filter
	GroupBy []query.Group[GroupField]
	Order   []query.Order[AggregatePart]
	Limit   *int
}
