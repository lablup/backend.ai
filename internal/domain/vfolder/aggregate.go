package vfolder

import "github.com/lablup/backend.ai/internal/domain/query"

// GroupField is a field the vfolder aggregate groups by.
type GroupField int

// The group fields. State, DesiredState and UsageMode are enum groups, ProjectID and
// StorageVolumeID are id groups, and CreatedAt is a time group that takes an interval and a
// time zone.
const (
	GroupState GroupField = iota
	GroupDesiredState
	GroupUsageMode
	GroupProjectID
	GroupStorageVolumeID
	GroupCreatedAt
)

// IsTime reports whether the group field is cut into time buckets.
func (f GroupField) IsTime() bool { return f == GroupCreatedAt }

// AggregatePart is the part of a group an aggregate orders by: the key of a group field
// (PartState to PartCreatedAt, which the aggregate must group by) or the number of vfolders
// of a group.
type AggregatePart int

// The parts an aggregate orders by.
const (
	PartState AggregatePart = iota
	PartDesiredState
	PartUsageMode
	PartProjectID
	PartStorageVolumeID
	PartCreatedAt
	PartCount
)

// AggregateInput is the input of the global aggregate. The filter is that of the search, so
// the count of the total equals the total of a search with the same filter: a filter with no
// state condition covers the ready vfolders only.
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
