package app_test

import (
	"fmt"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/deployment"
)

// A rolling update ends with the replicas of the new revision alone, with the default surge of
// 50% and no unavailable replica too.
func TestARollingUpdateEndsForEverySurgeAndUnavailable(t *testing.T) {
	for name, settings := range map[string]string{
		"surge 0 unavailable 1": `{"max_surge":{"count":0},"max_unavailable":{"count":1}}`,
		"surge 1 unavailable 0": `{"max_surge":{"count":1},"max_unavailable":{"count":0}}`,
		"default":               `{}`,
	} {
		for _, n := range []int{1, 2, 3} {
			t.Run(fmt.Sprintf("%s replicas %d", name, n), func(t *testing.T) {
				h := newHarness(t)
				d := h.newDeployed(deployment.StrategyRolling, settings, n)
				next := h.activate(d.id, 2, deployment.StrategyRolling, settings)
				h.settle(true, func() bool { return h.depState(d.id) == "ready" })
				old := h.count(`SELECT count(*) FROM replicas WHERE revision_id = $1 AND state <> 'terminated'`, d.current)
				filled := h.count(`SELECT count(*) FROM replicas WHERE revision_id = $1 AND state = 'running'`, next)
				if old != 0 || filled != n {
					t.Fatalf("replicas = %d old and %d new, want 0 and %d", old, filled, n)
				}
			})
		}
	}
}
