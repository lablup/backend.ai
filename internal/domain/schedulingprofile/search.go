package schedulingprofile

import "github.com/lablup/backend.ai/internal/domain/query"

// Filter is the filter of the search. The conditions that are set apply together, and And, Or
// and Not nest filters.
type Filter struct {
	EntityID          *query.UUIDFilter
	Name              *query.StringFilter
	Scheduler         *query.StringFilter
	AgentSelector     *query.StringFilter
	PreemptionEnabled *bool
	CreatedAt         *query.TimeFilter
	Labels            *query.EntityLabelRelationFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// OrderField is a field the search sorts by.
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

// GroupField is a field the aggregate groups by.
type GroupField int

// The group fields.
const (
	GroupScheduler GroupField = iota
	GroupAgentSelector
)

// AggregatePart is the part of a group an aggregate orders by: a key of a group field, or the
// number of profiles of a group.
type AggregatePart int

// The parts an aggregate orders by.
const (
	PartScheduler AggregatePart = iota
	PartAgentSelector
	PartCount
)

// AggregateInput is the input of the global aggregate. The filter is that of the search.
type AggregateInput struct {
	Filter Filter
	// GroupBy lists the group fields. Nil is no group: the answer is the total only.
	GroupBy []query.Group[GroupField]
	// Order lists the order keys of the groups, the first key first.
	Order []query.Order[AggregatePart]
	// Limit is the number of groups; nil is query.DefaultLimit.
	Limit *int
}
