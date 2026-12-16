package usagebucketapi

import (
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/usagebucket"
)

// Midnight returns the date of t at midnight UTC, the form the filter and the store use for a date.
func Midnight(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// DateFilter converts the dates of a date filter. A nil date is no condition, and no condition
// at all is a nil filter.
func DateFilter(before, after, equals, notEquals *time.Time) *query.TimeFilter {
	if before == nil && after == nil && equals == nil && notEquals == nil {
		return nil
	}
	day := func(t *time.Time) *time.Time {
		if t == nil {
			return nil
		}
		m := Midnight(*t)
		return &m
	}
	return &query.TimeFilter{Before: day(before), After: day(after), Equals: day(equals), NotEquals: day(notEquals)}
}

// Interval converts the name of a bucket size, in any case.
func Interval(k usagebucket.Kind, name string) (query.Interval, error) {
	switch strings.ToLower(name) {
	case "hour":
		return query.Hour, nil
	case "day":
		return query.Day, nil
	case "week":
		return query.Week, nil
	case "month":
		return query.Month, nil
	}
	return query.Day, InvalidFilter(k, "unknown interval "+name)
}

// PeriodStartGroup is the periodStart group of a request.
type PeriodStartGroup struct {
	Interval string
	Timezone string
}

// GroupBy is the group fields of a request. A nil field is not grouped by. The include flags
// are the `includeNull` of the request, nil for the default.
type GroupBy struct {
	PeriodStart *PeriodStartGroup
	// SlotName and Target are set to group by them: the value is includeNull.
	SlotName *GroupFlag
	Target   *GroupFlag
}

// GroupFlag is the `includeNull` option of a group field.
type GroupFlag struct{ IncludeNull *bool }

func (f GroupFlag) withoutNull() bool { return f.IncludeNull != nil && !*f.IncludeNull }

// Groups returns the group fields a request sets, in the fixed order of the fields.
func (g GroupBy) Groups(k usagebucket.Kind) ([]usagebucket.Group, error) {
	var out []usagebucket.Group
	if p := g.PeriodStart; p != nil {
		iv, err := Interval(k, p.Interval)
		if err != nil {
			return nil, err
		}
		out = append(out, usagebucket.Group{Field: usagebucket.GroupPeriodStart, Interval: iv, Timezone: p.Timezone})
	}
	if f := g.SlotName; f != nil {
		out = append(out, usagebucket.Group{Field: usagebucket.GroupSlotName, WithoutNull: f.withoutNull()})
	}
	if f := g.Target; f != nil {
		out = append(out, usagebucket.Group{Field: usagebucket.GroupTarget, WithoutNull: f.withoutNull()})
	}
	return out, nil
}

// AggregateOrder is one order key of the groups of a request: the one direction that is set.
type AggregateOrder struct {
	PeriodStart, SlotName, Target, Count, UsageSum, UsageMin, UsageMax *query.Direction
}

// Orders returns the order keys of a list of requests.
func Orders(keys []AggregateOrder) []query.Order[usagebucket.AggregatePart] {
	out := make([]query.Order[usagebucket.AggregatePart], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			part usagebucket.AggregatePart
			dir  *query.Direction
		}{
			{usagebucket.PartPeriodStart, k.PeriodStart}, {usagebucket.PartSlotName, k.SlotName}, {usagebucket.PartTarget, k.Target},
			{usagebucket.PartCount, k.Count}, {usagebucket.PartUsageSum, k.UsageSum},
			{usagebucket.PartUsageMin, k.UsageMin}, {usagebucket.PartUsageMax, k.UsageMax},
		} {
			if e.dir != nil {
				out = append(out, query.Order[usagebucket.AggregatePart]{Field: e.part, Direction: *e.dir})
			}
		}
	}
	return out
}

// SearchOrders returns the order keys of a list of search orders, each with the one direction
// that is set.
func SearchOrders(keys [][2]*query.Direction) []query.Order[usagebucket.OrderField] {
	out := make([]query.Order[usagebucket.OrderField], 0, len(keys))
	for _, k := range keys {
		for i, f := range []usagebucket.OrderField{usagebucket.OrderPeriodStart, usagebucket.OrderCreatedAt} {
			if k[i] != nil {
				out = append(out, query.Order[usagebucket.OrderField]{Field: f, Direction: *k[i]})
			}
		}
	}
	return out
}

// Key is the key of a group by the field: a field not in the request is nil.
type Key struct {
	// PeriodStart is the UTC instant at which the bucket of the group starts.
	PeriodStart *time.Time
	SlotName    *string
	// Target is the id of the domain, the project or the user.
	Target *uuid.UUID
	// Has tells which fields the request grouped by, so a response leaves the others out.
	Has [3]bool
}

// KeyOf puts the keys of a group on the fields of the request.
func KeyOf(groups []usagebucket.Group, keys []query.GroupKey) Key {
	var out Key
	for i, g := range groups {
		switch g.Field {
		case usagebucket.GroupPeriodStart:
			out.PeriodStart, out.Has[0] = keys[i].Time, true
		case usagebucket.GroupSlotName:
			out.SlotName, out.Has[1] = keys[i].Text, true
		case usagebucket.GroupTarget:
			out.Target, out.Has[2] = keys[i].UUID, true
		}
	}
	return out
}

// Usage is the AggregateDecimal of the usage of a set of buckets.
type Usage struct {
	Count         int
	Sum, Min, Max *string
}

// UsageOf returns the usage measure of the values of an aggregate.
func UsageOf(v query.AggregateValues) Usage {
	if len(v.Decimals) == 0 {
		return Usage{}
	}
	d := v.Decimals[0]
	text := func(x *query.Decimal) *string {
		if x == nil {
			return nil
		}
		s := string(*x)
		return &s
	}
	return Usage{Count: d.Count, Sum: text(d.Sum), Min: text(d.Min), Max: text(d.Max)}
}
