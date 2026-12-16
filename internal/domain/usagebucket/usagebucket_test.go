package usagebucket_test

import (
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/usagebucket"
)

func quantities(qs []usagebucket.Quantity) []string {
	out := make([]string, len(qs))
	for i, q := range qs {
		out[i] = q.SlotName + "=" + q.Quantity
	}
	return out
}

func bucket(days int, slots ...usagebucket.Slot) usagebucket.Bucket {
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	return usagebucket.Bucket{PeriodStart: start, PeriodEnd: start.AddDate(0, 0, days-1), Slots: slots}
}

func TestTrimDecimal(t *testing.T) {
	for in, want := range map[string]string{
		"3600.500000": "3600.5", "8.000000": "8", "0.000000": "0", "100": "100", "100.0010": "100.001", "10": "10",
	} {
		if got := usagebucket.TrimDecimal(in); got != want {
			t.Errorf("TrimDecimal(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDays(t *testing.T) {
	for days, want := range map[int]int{1: 1, 2: 2, 31: 31} {
		if got := bucket(days).Days(); got != want {
			t.Errorf("Days of %d = %d", days, got)
		}
	}
	b := bucket(1)
	b.PeriodEnd = b.PeriodStart.AddDate(0, 0, -3)
	if got := b.Days(); got != 1 {
		t.Errorf("an end before the start is 1 day, got %d", got)
	}
}

func TestComputedFields(t *testing.T) {
	b := bucket(4,
		usagebucket.Slot{Name: "cpu", Usage: "10.000000", Capacity: "8.000000"},
		usagebucket.Slot{Name: "mem", Usage: "100.500000", Capacity: "0.000000"},
		usagebucket.Slot{Name: "gpu", Usage: "1.000000", Capacity: "3.000000"})
	check := func(name string, got []usagebucket.Quantity, want ...string) {
		t.Helper()
		if g := quantities(got); !slices.Equal(g, want) {
			t.Errorf("%s = %v, want %v", name, g, want)
		}
	}
	check("resource usage", b.ResourceUsage(), "cpu=10", "mem=100.5", "gpu=1")
	check("capacity snapshot", b.CapacitySnapshot(), "cpu=8", "mem=0", "gpu=3")
	check("average daily usage", b.AverageDailyUsage(), "cpu=2.5", "mem=25.125", "gpu=0.25")
	check("usage capacity ratio leaves out a slot with no capacity", b.UsageCapacityRatio(), "cpu=1.25", "gpu=0.333333")
}

func TestValidateScopes(t *testing.T) {
	id := func() entity.ResourceGroupID { return entity.NewID[entity.ResourceGroupKind](uuid.Must(uuid.NewV7())) }
	many := make([]entity.ResourceGroupID, usagebucket.MaxScopes+1)
	for i := range many {
		many[i] = id()
	}
	dup := id()
	for name, tc := range map[string]struct {
		scopes []entity.ResourceGroupID
		ok     bool
	}{
		"none":      {nil, false},
		"one":       {[]entity.ResourceGroupID{id()}, true},
		"100":       {many[:usagebucket.MaxScopes], true},
		"101":       {many, false},
		"duplicate": {[]entity.ResourceGroupID{dup, dup}, false},
	} {
		if err := usagebucket.ValidateScopes(usagebucket.KindDomain, tc.scopes); (err == nil) != tc.ok {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestAggregateInputValidate(t *testing.T) {
	limit := func(n int) *int { return &n }
	period := usagebucket.Group{Field: usagebucket.GroupPeriodStart, Interval: query.Day, Timezone: "UTC"}
	slot := usagebucket.Group{Field: usagebucket.GroupSlotName}
	target := usagebucket.Group{Field: usagebucket.GroupTarget}
	for name, tc := range map[string]struct {
		in usagebucket.AggregateInput
		ok bool
	}{
		"total only":     {usagebucket.AggregateInput{}, true},
		"two groups":     {usagebucket.AggregateInput{GroupBy: []usagebucket.Group{period, slot}}, true},
		"three groups":   {usagebucket.AggregateInput{GroupBy: []usagebucket.Group{period, slot, target}}, false},
		"a group twice":  {usagebucket.AggregateInput{GroupBy: []usagebucket.Group{slot, slot}}, false},
		"limit 100":      {usagebucket.AggregateInput{Limit: limit(100)}, true},
		"limit 101":      {usagebucket.AggregateInput{Limit: limit(101)}, false},
		"limit negative": {usagebucket.AggregateInput{Limit: limit(-1)}, false},
		"an empty order": {usagebucket.AggregateInput{Order: []query.Order[usagebucket.AggregatePart]{}}, false},
	} {
		if err := tc.in.Validate(usagebucket.KindUser); (err == nil) != tc.ok {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestDefaultOrderIsPeriodStartDescending(t *testing.T) {
	o := usagebucket.DefaultOrder()
	if len(o) != 1 || o[0].Field != usagebucket.OrderPeriodStart || o[0].Direction != query.Desc {
		t.Errorf("order = %+v", o)
	}
}
