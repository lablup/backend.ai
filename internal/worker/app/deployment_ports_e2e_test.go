package app_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
)

// refusableSessions refuses every session creation while refuse is set.
type refusableSessions struct {
	fakeSessions
	refuse *bool
}

func (s refusableSessions) Create(ctx context.Context, tx pgx.Tx, in deployment.ReplicaSession) (deployment.SessionResult, error) {
	if *s.refuse {
		return rejectSessions{}.Create(ctx, tx, in)
	}
	return s.fakeSessions.Create(ctx, tx, in)
}

// Once the ports of a model revision are filled, the replicas made without them are replaced in
// steps: by the rolling settings, by the default ones for another strategy.
func TestReplicasWithoutPortsAreReplacedOnceTheRevisionHasThem(t *testing.T) {
	for name, c := range map[string]struct {
		strategy, settings string
		unavailable        int
		surge              int
	}{
		"rolling unavailable 1": {deployment.StrategyRolling, `{"max_surge":{"count":0},"max_unavailable":{"count":1}}`, 1, 0},
		"rolling surge 1":       {deployment.StrategyRolling, `{"max_surge":{"count":1},"max_unavailable":{"count":0}}`, 0, 1},
		"blue green":            {deployment.StrategyBlueGreen, `{}`, 0, 2},
		"canary":                {deployment.StrategyCanary, `{}`, 0, 2},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			d := h.newDeployed(c.strategy, c.settings, 3)
			h.migrated(`{"models":[{"service":{"port":8000}}]}`, d.current)
			for range 5 {
				h.round(true)
			}
			if n := h.undeclared(d.current); n != 3 {
				t.Fatalf("replicas without ports before the fill = %d, want the 3 that ran", n)
			}
			h.fillRevisions()
			h.replaces(d.current, 3, 3-c.unavailable, 3+c.surge)
		})
	}
}

// A refused creation during a replacement leaves the replicas that serve at the floor, and the
// replacement ends once the creation succeeds again.
func TestARefusedReplacementKeepsTheFloor(t *testing.T) {
	refuse := true
	h := newHarnessWith(t, refusableSessions{refuse: &refuse})
	h.retry = true
	d := h.newDeployed(deployment.StrategyRolling, `{"max_surge":{"count":0},"max_unavailable":{"count":1}}`, 3)
	h.migrated(`{"models":[{"service":{"port":8000}}]}`, d.current)
	h.fillRevisions()
	for range 10 {
		h.round(true)
	}
	if n := h.serves(d.current); n != 2 {
		t.Fatalf("replicas that serve while creations are refused = %d, want 2", n)
	}
	refuse = false
	h.exec(`DELETE FROM transition_history`)
	h.replaces(d.current, 3, 2, 3)
}

// undeclared counts the live replicas of the revision that did not declare its ports.
func (h *harness) undeclared(revision uuid.UUID) int {
	return h.count(`SELECT count(*) FROM replicas WHERE revision_id = $1 AND state IN ('creating', 'running') AND NOT ports_declared`, revision)
}

func (h *harness) serves(revision uuid.UUID) int {
	return h.count(`SELECT count(*) FROM replicas WHERE revision_id = $1 AND state = 'running' AND traffic = 'active'`, revision)
}

// replaces runs rounds until n replicas with ports serve and no other one is live, checking that
// at least floor served and at most ceiling were live in each, and that nothing changes after.
func (h *harness) replaces(revision uuid.UUID, n, floor, ceiling int) {
	h.t.Helper()
	const live = `SELECT count(*) FROM replicas WHERE revision_id = $1 AND state IN ('creating', 'running')`
	h.settle(true, func() bool {
		if got := h.serves(revision); got < floor {
			h.t.Fatalf("replicas that serve = %d, want %d or more", got, floor)
		}
		if got := h.count(live, revision); got > ceiling {
			h.t.Fatalf("live replicas = %d, want %d or fewer", got, ceiling)
		}
		return h.undeclared(revision) == 0 && h.serves(revision) == n && h.count(live, revision) == n
	})
	const all = `SELECT count(*) FROM replicas WHERE revision_id = $1`
	made := h.count(all, revision)
	for range 3 {
		h.round(true)
	}
	if got := h.count(all, revision); got != made {
		h.t.Fatalf("replicas made after the replacement = %d, want none", got-made)
	}
}
