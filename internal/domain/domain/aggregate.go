package domain

import "github.com/lablup/backend.ai/internal/domain/query"

// GroupField is a field the domain aggregate groups by.
type GroupField int

// The group fields. State and DesiredState are enum groups, CreatedAt and UpdatedAt are time
// groups that take an interval and a time zone.
const (
	GroupState GroupField = iota
	GroupDesiredState
	GroupCreatedAt
	GroupUpdatedAt
)

// IsTime reports whether the group field is cut into time buckets.
func (f GroupField) IsTime() bool { return f == GroupCreatedAt || f == GroupUpdatedAt }

// The value fields of an aggregate, which every aggregate reads. In an AggregateValues,
// Times holds the created_at and then the updated_at value, and Bools[0] the is_default value.
const (
	MeasureCreatedAt = iota
	MeasureUpdatedAt
	MeasureIsDefault
)

// AggregatePart is the part of a group an aggregate orders by: the key of a group field
// (PartState to PartUpdatedAt, which the aggregate must group by), the number of domains of
// a group, or a value of a group.
type AggregatePart int

// The parts an aggregate orders by.
const (
	PartState AggregatePart = iota
	PartDesiredState
	PartCreatedAt
	PartUpdatedAt
	PartCount
	PartCreatedAtMin
	PartCreatedAtMax
	PartUpdatedAtMin
	PartUpdatedAtMax
	PartIsDefaultTrueCount
	PartIsDefaultFalseCount
)

// AggregateInput is the input of the global aggregate. The filter is that of the search, so
// the count of the total equals the total of a search with the same filter: a filter with
// no state condition covers the ready domains only.
type AggregateInput struct {
	Filter Filter
	// GroupBy lists the group fields. Nil is no group: the answer is the total only. A field
	// that is given twice is rejected.
	GroupBy []query.Group[GroupField]
	// Order lists the order keys of the groups, the first key first. Nil orders by the group
	// keys ascending, and the keys break the tie of any other order.
	Order []query.Order[AggregatePart]
	// Limit is the number of groups; nil is query.DefaultLimit.
	Limit *int
}
