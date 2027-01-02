package workersession_test

import (
	"slices"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/common/replicausage"
)

func TestTheReplicaUsageHoldsTheStatesOfTheSessionLimits(t *testing.T) {
	t.Parallel()
	var want []string
	for _, st := range session.HoldingStates() {
		want = append(want, string(st))
	}
	if got := replicausage.HoldingStates(); !slices.Equal(got, want) {
		t.Errorf("holding states = %v, want %v", got, want)
	}
}
