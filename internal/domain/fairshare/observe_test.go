package fairshare_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/fairshare"
)

func at(h, m, s int) time.Time { return time.Date(2026, 12, 15, h, m, s, 0, time.UTC) }

func id() uuid.UUID { return uuid.Must(uuid.NewV7()) }

func kernel(started time.Time) fairshare.ObservedKernel {
	return fairshare.ObservedKernel{
		Kernel: id(), Session: id(), User: id(), Project: id(), Domain: id(), ResourceGroup: id(),
		StartedAt: started, Allocated: map[string]float64{"cpu": 2},
	}
}

func TestPlanRunningKernelStopsAtTheLastBoundary(t *testing.T) {
	k := kernel(at(7, 42, 30))
	records, until := k.Plan(at(7, 52, 15))
	require.Len(t, records, 2)
	assert.Equal(t, at(7, 50, 0), until)
	assert.Equal(t, at(7, 42, 30), records[0].PeriodStart)
	assert.Equal(t, at(7, 45, 0), records[0].PeriodEnd)
	assert.InDelta(t, 2*150, records[0].Usage["cpu"], 0)
	assert.InDelta(t, 2*300, records[1].Usage["cpu"], 0)
}

func TestPlanContinuesFromTheLastObservation(t *testing.T) {
	k := kernel(at(7, 0, 0))
	seen := at(7, 45, 0)
	k.LastObservedAt = &seen
	records, until := k.Plan(at(7, 52, 15))
	require.Len(t, records, 1)
	assert.Equal(t, seen, records[0].PeriodStart)
	assert.Equal(t, at(7, 50, 0), until)
}

func TestPlanTerminatedKernelEndsPartial(t *testing.T) {
	k := kernel(at(7, 0, 0))
	seen, ended := at(7, 45, 0), at(7, 47, 10)
	k.LastObservedAt, k.TerminatedAt = &seen, &ended
	records, until := k.Plan(at(9, 0, 0))
	require.Len(t, records, 1)
	assert.Equal(t, ended, until)
	assert.InDelta(t, 2*130, records[0].Usage["cpu"], 0)
}

func TestPlanHasNothingToObserveWithinASlice(t *testing.T) {
	k := kernel(at(7, 50, 0))
	records, until := k.Plan(at(7, 52, 15))
	assert.Empty(t, records)
	assert.Equal(t, at(7, 50, 0), until)
}

func TestPlanTwiceGivesTheSameRecords(t *testing.T) {
	k := kernel(at(7, 42, 30))
	a, ua := k.Plan(at(8, 0, 0))
	b, ub := k.Plan(at(8, 0, 0))
	assert.Equal(t, a, b)
	assert.Equal(t, ua, ub)
}

func TestAggregateBucketsSumsByDayAndLevel(t *testing.T) {
	k := kernel(at(23, 55, 0))
	records, _ := k.Plan(time.Date(2026, 12, 16, 0, 10, 0, 0, time.UTC))
	require.Len(t, records, 3)
	b := fairshare.AggregateBuckets(records)
	require.Len(t, b.Domains, 2)
	assert.Equal(t, time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC), b.Domains[0].Day)
	assert.InDelta(t, 2*300, b.Domains[0].Usage["cpu"], 0)
	assert.Equal(t, time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC), b.Domains[1].Day)
	assert.InDelta(t, 2*600, b.Domains[1].Usage["cpu"], 0)
	require.Len(t, b.Projects, 2)
	require.Len(t, b.Users, 2)
	assert.Equal(t, k.User, b.Users[0].User)
	assert.Equal(t, uuid.Nil, b.Domains[0].Project)
	assert.Equal(t, uuid.Nil, b.Projects[0].User)
}

func TestPlanStopsAfterOneDayOfSlices(t *testing.T) {
	k := kernel(at(7, 2, 0).AddDate(0, 0, -10))
	records, end := k.Plan(at(7, 2, 0))
	require.Len(t, records, fairshare.MaxPassSlices)
	assert.Equal(t, at(7, 0, 0).AddDate(0, 0, -9), end)
	assert.Equal(t, end, records[len(records)-1].PeriodEnd)

	k.LastObservedAt = &end
	next, _ := k.Plan(at(7, 2, 0))
	require.NotEmpty(t, next)
	assert.Equal(t, end, next[0].PeriodStart)
}

func TestPlanOfAKernelNeverObservedStartsAtTheLookback(t *testing.T) {
	k := kernel(at(7, 0, 0).AddDate(0, 0, -10))
	k.LookbackDays = 2
	records, _ := k.Plan(at(0, 7, 0))
	require.NotEmpty(t, records)
	assert.Equal(t, time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC), records[0].PeriodStart)
}

func TestPlanOfAKernelObservedBeforeIgnoresTheLookback(t *testing.T) {
	k := kernel(at(7, 0, 0).AddDate(0, 0, -10))
	seen := at(7, 45, 0).AddDate(0, 0, -5)
	k.LookbackDays, k.LastObservedAt = 2, &seen
	records, _ := k.Plan(at(0, 7, 0))
	assert.Equal(t, seen, records[0].PeriodStart)
}

func TestValidateScopes(t *testing.T) {
	one := []entity.ResourceGroupID{entity.NewID[entity.ResourceGroupKind](id())}
	many := make([]entity.ResourceGroupID, fairshare.MaxScopes+1)
	for i := range many {
		many[i] = entity.NewID[entity.ResourceGroupKind](id())
	}
	for name, tc := range map[string]struct {
		scopes []entity.ResourceGroupID
		ok     bool
	}{
		"none":     {nil, false},
		"one":      {one, true},
		"twice":    {append(one, one[0]), false},
		"100":      {many[:fairshare.MaxScopes], true},
		"over 100": {many, false},
	} {
		t.Run(name, func(t *testing.T) {
			err := fairshare.ValidateScopes(fairshare.DomainShareType(), tc.scopes)
			assert.Equal(t, tc.ok, err == nil)
		})
	}
}
