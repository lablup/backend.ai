package resourcepreset

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Filter is the filter of the resource preset search. The conditions that are set apply
// together, and And, Or and Not nest filters.
type Filter struct {
	EntityID        *query.UUIDFilter
	Name            *query.StringFilter
	ResourceGroupID *query.UUIDFilter
	CreatedAt       *query.TimeFilter
	Labels          *query.EntityLabelRelationFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// OrderField is a field the resource preset search sorts by.
type OrderField int

// The order fields.
const (
	OrderCreatedAt OrderField = iota
	OrderName
)

// SearchInput is the input of the global, the scoped and the public search.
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

// GroupListInput is the input of the list of the resource presets under several resource
// groups. Each group has its own page: Filter, Order, Page and Skip apply to each of them.
type GroupListInput struct {
	Groups []entity.ResourceGroupID
	SearchInput
}

// GroupList is the page of the resource presets under one resource group.
type GroupList struct {
	GroupID entity.ResourceGroupID
	Page    query.Result[ResourcePreset]
}

// GroupField is a field the resource preset aggregate groups by.
type GroupField int

// The group fields.
const (
	GroupResourceGroup GroupField = iota
)

// AggregatePart is the part of a group an aggregate orders by.
type AggregatePart int

// The parts an aggregate orders by.
const (
	PartResourceGroup AggregatePart = iota
	PartCount
)

// AggregateInput is the input of the global aggregate. The filter is that of the search.
type AggregateInput struct {
	Filter  Filter
	GroupBy []query.Group[GroupField]
	Order   []query.Order[AggregatePart]
	// Limit is the number of groups; nil is query.DefaultLimit.
	Limit *int
	// WithoutNull leaves the group of the presets of no resource group out of the groups. The
	// total still counts them.
	WithoutNull bool
}
