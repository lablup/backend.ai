package deployment

import "github.com/lablup/backend.ai/internal/domain/query"

// GroupField is a field the deployment aggregate groups by.
type GroupField int

// The group fields. State, DesiredState and Strategy are text groups and CreatedAt is a time
// group that takes an interval and a time zone.
const (
	GroupByState GroupField = iota
	GroupByDesiredState
	GroupByStrategy
	GroupByCreatedAt
)

// IsTime reports whether the group field is cut into time buckets.
func (f GroupField) IsTime() bool { return f == GroupByCreatedAt }

// AggregatePart is the part of a group an aggregate orders by: the key of a group field
// (PartState to PartCreatedAt, which the aggregate must group by) or the number of
// deployments of a group.
type AggregatePart int

// The parts an aggregate orders by.
const (
	PartState AggregatePart = iota
	PartDesiredState
	PartStrategy
	PartCreatedAt
	PartCount
)

// AggregateInput is the input of an aggregate. The filter is that of the search, so the total
// counts the rows a search of the same filter counts.
type AggregateInput struct {
	Filter Filter
	// GroupBy lists the group fields. Nil is no group: the answer is the total only.
	GroupBy []query.Group[GroupField]
	// Order lists the order keys of the groups, the first key first. Nil orders by the group
	// keys ascending.
	Order []query.Order[AggregatePart]
	// Limit is the number of groups; nil is query.DefaultLimit.
	Limit *int
}

// ScopedAggregate is the answer of the aggregate of one scope: the values, or the error that
// refused or failed the scope.
type ScopedAggregate struct {
	Scope  Scope
	Result query.AggregateResult
	Err    error
}
