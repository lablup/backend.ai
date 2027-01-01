package app_test

import (
	"context"
	"testing"
	"time"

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
	t.Parallel()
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

// Surge and unavailable that both round to 0 replace one replica at a time.
func TestAReplacementEndsWhenSurgeAndUnavailableRoundToZero(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	d := h.newDeployed(deployment.StrategyRolling, `{"max_surge":{"count":0},"max_unavailable":{"percent":0.5}}`, 1)
	h.migrated(`{"models":[{"service":{"port":8000}}]}`, d.current)
	h.fillRevisions()
	h.replaces(d.current, 1, 0, 1)
}

// A group that waits for its new replica to serve does not take the place of a later group in
// the scale candidates.
func TestAWaitingReplacementDoesNotHoldTheScaleCandidates(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	const settings = `{"max_surge":{"count":1},"max_unavailable":{"count":0}}`
	waiting := h.newDeployed(deployment.StrategyRolling, settings, 1)
	h.migrated(`{"models":[{"service":{"port":8000}}]}`, waiting.current)
	h.fillRevisions()
	// The new replica stays creating: its session does not run.
	for range 3 {
		h.round(false)
	}
	later := h.newDeployed(deployment.StrategyRolling, `{}`, 1)
	h.exec(`UPDATE replicas SET state = 'terminated', traffic = 'inactive' WHERE revision_id = $1`, later.current)
	got, err := h.store.ScaleCandidates(h.ctx, deployment.GroupReady, deployment.Scan[deployment.ReplicaGroupKind]{
		Backoff: deployment.Backoff{Base: time.Second, Max: time.Minute}, Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].UUID() != later.group {
		t.Fatalf("candidates = %v, want the later group %s and not the waiting one %s", got, later.group, waiting.group)
	}
}

// A group whose rolling settings cannot be read is a candidate, so that scaling it records its
// failure, and it does not stop the scan of the other groups.
func TestUnreadableSettingsDoNotStopTheScaleCandidates(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	broken := h.newDeployed(deployment.StrategyRolling, `{"max_surge":{"count":3000000000}}`, 1)
	h.migrated(`{"models":[{"service":{"port":8000}}]}`, broken.current)
	h.fillRevisions()
	later := h.newDeployed(deployment.StrategyRolling, `{}`, 1)
	h.exec(`UPDATE replicas SET state = 'terminated', traffic = 'inactive' WHERE revision_id = $1`, later.current)
	got, err := h.store.ScaleCandidates(h.ctx, deployment.GroupReady, deployment.Scan[deployment.ReplicaGroupKind]{
		Backoff: deployment.Backoff{Base: time.Second, Max: time.Minute}, Limit: 64})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].UUID() != broken.group || got[1].UUID() != later.group {
		t.Fatalf("candidates = %v, want %s and %s", got, broken.group, later.group)
	}
	if _, err := h.store.ScaleGroups(h.ctx, deployment.GroupReady, got[:1]); err == nil {
		t.Fatal("scaling the group with unreadable settings succeeded")
	}
}

// A refused creation during a replacement leaves the replicas that serve at the floor, and the
// replacement ends once the creation succeeds again.
func TestARefusedReplacementKeepsTheFloor(t *testing.T) {
	t.Parallel()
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
