package agent

import (
	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Filter is the filter of the agent search. The conditions that are set apply together, and And,
// Or and Not nest filters.
type Filter struct {
	EntityID        *query.UUIDFilter
	Name            *query.StringFilter
	Status          *query.EnumFilter[Status]
	Schedulable     *bool
	ResourceGroupID *query.UUIDFilter
	Architecture    *query.StringFilter
	Region          *query.StringFilter
	Labels          *query.EntityLabelRelationFilter
	// Sessions are the sessions that have a current kernel on the agent, Kernels the kernels on it.
	Sessions *query.Relation[SessionFilter]
	Kernels  *query.Relation[KernelFilter]

	And []Filter
	Or  []Filter
	Not []Filter
}

// SessionFilter is the filter of the related sessions: the fields of the session search that a
// relation reads, with the enum conditions in the stored values (lower case).
type SessionFilter struct {
	EntityID          *query.UUIDFilter
	Name              *query.StringFilter
	Kind              *query.EnumFilter[string]
	IsPreemptible     *bool
	Tag               *query.StringFilter
	State             *query.EnumFilter[string]
	DesiredState      *query.EnumFilter[string]
	Result            *query.EnumFilter[string]
	NetworkType       *query.EnumFilter[string]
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
}

// KernelFilter is the filter of the related kernels. State and Result hold the stored values
// (lower case). Without a condition on the state, the relation reads the current kernels only.
type KernelFilter struct {
	ID            *query.UUIDFilter
	SessionID     *query.UUIDFilter
	KernelGroupID *query.UUIDFilter
	AgentID       *query.UUIDFilter
	State         *query.EnumFilter[string]
	Result        *query.EnumFilter[string]
	CreatedAt     *query.TimeFilter
	StartedAt     *query.TimeFilter
	TerminatedAt  *query.TimeFilter
}

// OrderField is a field the agent search sorts by.
type OrderField int

// The order fields.
const (
	OrderCreatedAt OrderField = iota
	OrderName
	OrderFirstContactAt
)

// SearchInput is the input of the global and the scoped search.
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

// Scope is the scope of a scoped agent search. The ids of every list are ORed. A domain, a
// project or a user reads the agents of the resource groups related to it.
type Scope struct {
	ResourceGroups []entity.ResourceGroupID
	Domains        []entity.DomainID
	Projects       []entity.ProjectID
	Users          []entity.UserID
}

// IsEmpty reports whether the scope names nothing.
func (s Scope) IsEmpty() bool {
	return len(s.ResourceGroups)+len(s.Domains)+len(s.Projects)+len(s.Users) == 0
}

// GroupListInput is the input of the list of the agents under several resource groups. Each
// group has its own page: Filter, Order, Page and Skip apply to each of them.
type GroupListInput struct {
	Groups []entity.ResourceGroupID
	SearchInput
}

// GroupList is the page of the agents under one resource group.
type GroupList struct {
	GroupID entity.ResourceGroupID
	Page    query.Result[Agent]
}

// GroupField is a field the agent aggregate groups by.
type GroupField int

// The group fields.
const (
	GroupStatus GroupField = iota
	GroupResourceGroup
	GroupSchedulable
	GroupArchitecture
)

// AggregatePart is the part of a group an aggregate orders by.
type AggregatePart int

// The parts an aggregate orders by.
const (
	PartStatus AggregatePart = iota
	PartResourceGroup
	PartSchedulable
	PartArchitecture
	PartCount
)

// AggregateInput is the input of the global aggregate. The filter is that of the search.
type AggregateInput struct {
	Filter  Filter
	GroupBy []query.Group[GroupField]
	Order   []query.Order[AggregatePart]
	// Limit is the number of groups; nil is query.DefaultLimit.
	Limit *int
	// WithoutNull leaves the group of a null key out of the groups of the id fields.
	WithoutNull bool
}

// InstalledAgentsInput is the input of the list of the agents an image is installed on.
type InstalledAgentsInput struct {
	Images []entity.ImageID
	Page   query.Page
	Skip   query.Skip
}

// InstalledAgents is the page of the agents one image is installed on.
type InstalledAgents struct {
	ImageID entity.ImageID
	Page    query.Result[Agent]
}

// IDs returns the uuids of ids.
func IDs[T interface{ UUID() uuid.UUID }](ids []T) []uuid.UUID {
	out := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		out[i] = id.UUID()
	}
	return out
}
