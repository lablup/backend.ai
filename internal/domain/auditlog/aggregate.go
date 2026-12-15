package auditlog

import (
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// GroupField is a field the aggregate groups by. All are text or id groups.
type GroupField int

// The group fields.
const (
	GroupEntityType GroupField = iota
	GroupOperation
	GroupStatus
	GroupActionName
	GroupTriggeredBy
)

// AggregatePart is the part of a group an aggregate orders by: the key of a group field
// (which the aggregate must group by), or the number of records of a group.
type AggregatePart int

// The parts an aggregate orders by.
const (
	PartEntityType AggregatePart = iota
	PartOperation
	PartStatus
	PartActionName
	PartTriggeredBy
	PartCount
)

// Group is one group field of an aggregate. WithoutNull leaves the group with a null key out of
// the groups; the total still counts those records.
type Group struct {
	Field       GroupField
	WithoutNull bool
}

// AggregateInput is the input of the global aggregate. The filter names a created_at range.
type AggregateInput struct {
	Filter Filter
	// GroupBy lists the group fields. Nil is no group: the answer is the total only.
	GroupBy []Group
	// Order lists the order keys of the groups, the first key first.
	Order []query.Order[AggregatePart]
	// Limit is the number of groups; nil is query.DefaultLimit.
	Limit *int
}

// Validate checks that the filter has a created_at condition, as the aggregate of the whole
// table needs a time range, and that no group field is given twice.
func (in AggregateInput) Validate() error {
	if !hasTimeCondition(in.Filter.CreatedAt) {
		return errcode.NewEntity(Type(), errcode.Search, errcode.InvalidInput).WithMsg("an aggregate needs a createdAt condition: before, after or equals")
	}
	for i, g := range in.GroupBy {
		for _, earlier := range in.GroupBy[:i] {
			if earlier.Field == g.Field {
				return errcode.NewEntity(Type(), errcode.Search, errcode.InvalidInput).WithMsg("a group field is given twice")
			}
		}
	}
	return nil
}

func hasTimeCondition(f *query.TimeFilter) bool {
	return f != nil && (f.Before != nil || f.After != nil || f.Equals != nil)
}
