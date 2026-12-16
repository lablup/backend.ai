package usagebucket

import (
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// GroupField is a field the aggregate groups by.
type GroupField int

// The group fields. GroupTarget is the domain, the project or the user, by the kind.
const (
	GroupPeriodStart GroupField = iota
	GroupSlotName
	GroupTarget
)

// AggregatePart is the part of a group an aggregate orders by.
type AggregatePart int

// The parts an aggregate orders by.
const (
	PartPeriodStart AggregatePart = iota
	PartSlotName
	PartTarget
	PartCount
	PartUsageSum
	PartUsageMin
	PartUsageMax
)

// Group is one group field of an aggregate. Interval and Timezone are for GroupPeriodStart:
// a bucket starts at the start of the interval, in the time zone, an IANA name. WithoutNull
// leaves the group with a null key out of the groups; the total still counts those rows.
type Group struct {
	Field       GroupField
	Interval    query.Interval
	Timezone    string
	WithoutNull bool
}

// MaxGroupBy is the number of group fields an aggregate takes at most.
const MaxGroupBy = 2

// MaxLimit is the number of groups an aggregate returns at most.
const MaxLimit = 100

// AggregateInput is the input of the global aggregate. The measure is the usage of the slots,
// in count, sum, minimum and maximum.
type AggregateInput struct {
	Filter Filter
	// GroupBy lists the group fields, in the order periodStart, slot name, target. Nil is no
	// group: the answer is the total only.
	GroupBy []Group
	// Order lists the order keys of the groups, the first key first.
	Order []query.Order[AggregatePart]
	// Limit is the number of groups; nil is query.DefaultLimit.
	Limit *int
}

// Validate checks the number of group fields, that none is given twice and that the limit is
// in range.
func (in AggregateInput) Validate(k Kind) error {
	invalid := func(msg string) error {
		return errcode.NewEntity(k.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
	}
	if len(in.GroupBy) > MaxGroupBy {
		return invalid("groupBy takes at most 2 fields")
	}
	for i, g := range in.GroupBy {
		for _, earlier := range in.GroupBy[:i] {
			if earlier.Field == g.Field {
				return invalid("a group field is given twice")
			}
		}
	}
	if in.Limit != nil && (*in.Limit < 0 || *in.Limit > MaxLimit) {
		return invalid("limit is out of range 0 to 100")
	}
	if in.Order != nil && len(in.Order) == 0 {
		return invalid("order must not be empty")
	}
	return nil
}
