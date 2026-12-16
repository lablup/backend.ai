package fairshare_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/lablup/backend.ai/internal/domain/fairshare"
)

func TestAverageDailyDecayedUsageDividesByTheDaysOfTheLookback(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 0, 3)
	s := fairshare.Snapshot{
		LookbackStart: &start, LookbackEnd: &end,
		TotalDecayedUsage: []fairshare.Slot{{Name: "cpu", Quantity: "10"}, {Name: "mem", Quantity: "1"}},
	}
	assert.Equal(t, []fairshare.Slot{{Name: "cpu", Quantity: "2.500000"}, {Name: "mem", Quantity: "0.250000"}}, s.AverageDailyDecayedUsage())
}

func TestAverageDailyDecayedUsageIsEmptyBeforeTheFirstCalculation(t *testing.T) {
	s := fairshare.Snapshot{TotalDecayedUsage: []fairshare.Slot{{Name: "cpu", Quantity: "10"}}}
	assert.Empty(t, s.AverageDailyDecayedUsage())
}
