package image

import "github.com/lablup/backend.ai/internal/domain/query"

// GroupField is a field the image aggregate groups by.
type GroupField int

// The group fields.
const (
	GroupType GroupField = iota
	GroupArchitecture
	GroupNamespaceID
	GroupState
)

// AggregatePart is the part of a group an aggregate orders by: the key of a group field
// (PartType to PartState, which the aggregate must group by) or the number of images of a
// group.
type AggregatePart int

// The parts an aggregate orders by.
const (
	PartType AggregatePart = iota
	PartArchitecture
	PartNamespaceID
	PartState
	PartCount
)

// AggregateInput is the input of the global aggregate. The filter is that of the search, so
// the count of the total equals the total of a search with the same filter.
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
