package fairshare

import (
	"math/big"

	"github.com/lablup/backend.ai/internal/domain/query"
)

// hoursPerDay converts the lookback range, a date at 00:00 UTC on both ends, to days.
const hoursPerDay = 24

// AverageDailyDecayedUsage is the decayed usage of each slot per day of the lookback, computed
// from the snapshot as the API reads it. The lookback has an end - start + 1 days. A snapshot
// that has not been calculated has no lookback and no usage.
func (s Snapshot) AverageDailyDecayedUsage() []Slot {
	out := make([]Slot, 0, len(s.TotalDecayedUsage))
	if s.LookbackStart == nil || s.LookbackEnd == nil {
		return out
	}
	days := int64(s.LookbackEnd.Sub(*s.LookbackStart).Hours()/hoursPerDay) + 1
	if days < 1 {
		return out
	}
	for _, slot := range s.TotalDecayedUsage {
		total, ok := new(big.Rat).SetString(string(slot.Quantity))
		if !ok {
			continue
		}
		avg := new(big.Rat).Quo(total, new(big.Rat).SetInt64(days))
		out = append(out, Slot{Name: slot.Name, Quantity: query.Decimal(avg.FloatString(averageDigits))})
	}
	return out
}

// averageDigits is the digits after the point of an average, as the calculated values have.
const averageDigits = 6
