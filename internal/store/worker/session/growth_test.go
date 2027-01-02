package workersession

import (
	"math/big"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/store/common/replicausage"
)

func TestGrowthComparesWhatIsHeldNotTheNumber(t *testing.T) {
	cpu, mem := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	held := func(replicas, c, m int64) replicausage.Total {
		return replicausage.Total{Replicas: replicas, Slots: []replicausage.Slot{
			{ID: cpu, Name: "cpu", Quantity: big.NewRat(c, 1)}, {ID: mem, Name: "cuda.mem", Quantity: big.NewRat(m, 1)},
		}}
	}
	cases := map[string]struct {
		before, after replicausage.Total
		more          bool
		slots         []string
	}{
		"1 cpu x 10 to 8 cpu x 2":     {before: held(10, 10, 0), after: held(2, 16, 0), slots: []string{"cpu"}},
		"back to the larger revision": {before: held(2, 2, 0), after: held(2, 16, 0), slots: []string{"cpu"}},
		"fewer of the same":           {before: held(10, 10, 0), after: held(2, 2, 0)},
		"the same again":              {before: held(3, 3, 200), after: held(3, 3, 200)},
		"more replicas":               {before: held(2, 2, 0), after: held(3, 2, 0), more: true},
		"device memory appears":       {before: held(1, 1, 0), after: held(1, 1, 100), slots: []string{"cuda.mem"}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			more, demand := growth(tc.before, tc.after)
			var slots []string
			for _, s := range demand {
				slots = append(slots, s.Name)
			}
			if more != tc.more || !slices.Equal(slots, tc.slots) {
				t.Errorf("growth = %v, %v, want %v, %v", more, slots, tc.more, tc.slots)
			}
		})
	}
}
