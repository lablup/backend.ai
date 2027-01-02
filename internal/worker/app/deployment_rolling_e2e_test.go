package app_test

import (
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
)

// A rolling update ends with the replicas of the new revision alone, with the default surge of
// 50% and no unavailable replica too.
func TestARollingUpdateEndsForEverySurgeAndUnavailable(t *testing.T) {
	t.Parallel()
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

// A rolling update goes on to the new revision when replicas of the current one are gone. The
// replicas that serve do not fall under what they were after the loss, or under the floor of
// max_unavailable.
func TestARollingUpdateEndsAfterReplicasOfTheCurrentRevisionAreLost(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		settings    string
		unavailable func(n int) int
	}{
		"surge 0 unavailable 1": {`{"max_surge":{"count":0},"max_unavailable":{"count":1}}`, func(int) int { return 1 }},
		"surge 1 unavailable 0": {`{"max_surge":{"count":1},"max_unavailable":{"count":0}}`, func(int) int { return 0 }},
		"surge 50%":             {`{}`, func(int) int { return 0 }},
		"surge 100%":            {`{"max_surge":{"percent":1},"max_unavailable":{"count":0}}`, func(int) int { return 0 }},
	} {
		for _, n := range []int{1, 2, 3} {
			for _, lost := range []int{1, n} {
				t.Run(fmt.Sprintf("%s replicas %d lost %d", name, n, lost), func(t *testing.T) {
					h := newHarness(t)
					d := h.newDeployed(deployment.StrategyRolling, c.settings, n)
					next := h.activate(d.id, 2, deployment.StrategyRolling, c.settings)
					h.settle(false, func() bool { return h.depState(d.id) == "deploying" })
					h.lose(d.current, lost)
					h.rollsOut(d, next, n, n-c.unavailable(n))
				})
			}
		}
	}
}

// A revision that gets no new replica is replaced by the next one though it has lost a replica
// while the deployment was ready.
func TestARollingUpdateReplacesAnUnfilledRevisionThatLostAReplica(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	d := h.newDeployed(deployment.StrategyRolling, `{}`, 3)
	h.migrated(`{"models":[{"service":{"port":8000}}]}`, d.current)
	h.lose(d.current, 1)
	for range 5 {
		h.round(true)
	}
	next := h.activate(d.id, 2, deployment.StrategyRolling, `{}`)
	h.rollsOut(d, next, 3, 3)
}

// lose ends the sessions of count replicas of the revision, as a failed node does.
func (h *harness) lose(revision uuid.UUID, count int) {
	h.exec(`UPDATE sessions SET state = 'terminated', desired_state = 'terminated', terminated_at = now(), state_changed_at = now()
		WHERE replica_id IN (SELECT id FROM replicas WHERE revision_id = $1 AND state = 'running' ORDER BY id LIMIT $2)`, revision, count)
}

// rollsOut runs the deployment until it is ready and checks that it serves n replicas of next
// alone. In every round at least floor replicas served, or as many as served when it was called.
func (h *harness) rollsOut(d deployed, next uuid.UUID, n, floor int) {
	h.t.Helper()
	const serving = `SELECT count(*) FROM replicas r JOIN sessions s ON s.replica_id = r.id
		WHERE r.deployment_id = $1 AND r.state = 'running' AND r.traffic = 'active' AND s.state = 'running'`
	floor = min(floor, h.count(serving, d.id))
	least := n
	h.settle(true, func() bool {
		least = min(least, h.count(serving, d.id))
		return h.depState(d.id) == "ready" && h.count(`SELECT count(*) FROM replicas WHERE revision_id = $1 AND state = 'running'`, next) == n
	})
	if least < floor {
		h.t.Fatalf("replicas that served = %d at the least, want %d", least, floor)
	}
	if old := h.count(`SELECT count(*) FROM replicas WHERE revision_id = $1 AND state <> 'terminated'`, d.current); old != 0 {
		h.t.Fatalf("%d replicas of the old revision remain", old)
	}
}
