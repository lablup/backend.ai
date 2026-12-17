package resourcegroup

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Filter is the filter of the resource group search. The conditions that are set apply
// together, and And, Or and Not nest filters.
type Filter struct {
	EntityID            *query.UUIDFilter
	Name                *query.StringFilter
	Description         *query.StringFilter
	IsActive            *bool
	IsPublic            *bool
	IsDefault           *bool
	SchedulingProfileID *query.UUIDFilter
	SessionProfileID    *query.UUIDFilter
	CreatedAt           *query.TimeFilter
	Labels              *query.EntityLabelRelationFilter
	// Domains, Projects and Users filter the relations of the resource group to the scopes
	// of the kind. Sessions and Deployments filter the sessions and the deployments that run
	// in the resource group.
	Domains     *query.Relation[RelationFilter[entity.DomainKind]]
	Projects    *query.Relation[RelationFilter[entity.ProjectKind]]
	Users       *query.Relation[RelationFilter[entity.UserKind]]
	Sessions    *query.Relation[SessionFilter]
	Deployments *query.Relation[DeploymentFilter]

	And []Filter
	Or  []Filter
	Not []Filter
}

// OrderField is a field the resource group search sorts by.
type OrderField int

// The order fields.
const (
	OrderCreatedAt OrderField = iota
	OrderName
)

// SearchInput is the input of the global search.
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

// GroupField is a field the resource group aggregate groups by.
type GroupField int

// The group fields.
const (
	GroupSchedulingProfile GroupField = iota
	GroupIsActive
	GroupIsPublic
)

// AggregatePart is the part of a group an aggregate orders by.
type AggregatePart int

// The parts an aggregate orders by.
const (
	PartSchedulingProfile AggregatePart = iota
	PartIsActive
	PartIsPublic
	PartCount
)

// AggregateInput is the input of the global aggregate. The filter is that of the search.
type AggregateInput struct {
	Filter  Filter
	GroupBy []query.Group[GroupField]
	Order   []query.Order[AggregatePart]
	// Limit is the number of groups; nil is query.DefaultLimit.
	Limit *int
}
