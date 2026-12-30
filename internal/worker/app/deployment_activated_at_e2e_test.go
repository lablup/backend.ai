package app_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
)

// activatedAt reads the time the revision became the current revision, nil when it never did.
func (h *harness) activatedAt(revision uuid.UUID) *time.Time {
	h.t.Helper()
	var at *time.Time
	if err := h.pool.QueryRow(h.ctx, `SELECT activated_at FROM deployment_revisions WHERE id = $1`, revision).Scan(&at); err != nil {
		h.t.Fatal(err)
	}
	return at
}

// activatedBefore records that the revision became the current revision an hour ago and
// returns that time.
func (h *harness) activatedBefore(revision uuid.UUID) time.Time {
	h.t.Helper()
	h.exec(`UPDATE deployment_revisions SET activated_at = now() - interval '1 hour' WHERE id = $1`, revision)
	return *h.activatedAt(revision)
}

func TestTheFirstRevisionGetsItsActivationTimeWhenItBecomesCurrent(t *testing.T) {
	h := newHarness(t)
	d := h.newDeployed(deployment.StrategyRolling, `{}`, 0)
	h.settle(false, func() bool { return h.depState(d.id) == "deploying" })
	if at := h.activatedAt(d.current); at != nil {
		t.Fatalf("activated_at while the first revision deploys = %s, want NULL", at)
	}
	h.settle(true, func() bool { return h.depState(d.id) == "ready" })
	if h.activatedAt(d.current) == nil {
		t.Fatal("activated_at of the first revision is NULL after it became current")
	}
}

func TestARollingUpdateGivesTheNewRevisionItsActivationTimeAndKeepsThePrevious(t *testing.T) {
	h := newHarness(t)
	d := h.newDeployed(deployment.StrategyRolling, `{}`, 2)
	before := h.activatedBefore(d.current)
	next := h.activate(d.id, 2, deployment.StrategyRolling, `{}`)
	h.settle(true, func() bool { return h.depState(d.id) == "ready" })
	at := h.activatedAt(next)
	if at == nil || !at.After(before) {
		t.Fatalf("activated_at of the new revision = %v, want a time after %s", at, before)
	}
	if got := h.activatedAt(d.current); got == nil || !got.Equal(before) {
		t.Fatalf("activated_at of the previous revision = %v, want %s unchanged", got, before)
	}
}

func TestARevisionWhoseRolloutHasNotFinishedHasNoActivationTime(t *testing.T) {
	h := newHarness(t)
	d := h.newDeployed(deployment.StrategyRolling, `{}`, 2)
	next := h.activate(d.id, 2, deployment.StrategyRolling, `{}`)
	h.settle(false, func() bool {
		return h.count(`SELECT count(*) FROM replicas WHERE revision_id = $1 AND state = 'creating'`, next) > 0
	})
	if at := h.activatedAt(next); at != nil {
		t.Fatalf("activated_at of a revision that still rolls out = %s, want NULL", at)
	}
}

func TestARolledBackRevisionHasNoActivationTime(t *testing.T) {
	h := newHarness(t)
	d := h.newDeployed(deployment.StrategyRolling, `{}`, 2)
	before := h.activatedBefore(d.current)
	h.exec(`UPDATE deployments SET deploying_timeout_seconds = 1 WHERE id = $1`, d.id)
	next := h.activate(d.id, 2, deployment.StrategyRolling, `{}`)
	h.settle(false, func() bool { return h.depState(d.id) == "deploying" })
	h.exec(`UPDATE deployments SET state_changed_at = now() - interval '1 hour' WHERE id = $1`, d.id)
	h.settle(false, func() bool { return h.depState(d.id) == "ready" })
	if at := h.activatedAt(next); at != nil {
		t.Fatalf("activated_at of the rolled back revision = %s, want NULL", at)
	}
	if got := h.activatedAt(d.current); got == nil || !got.Equal(before) {
		t.Fatalf("activated_at of the revision that stayed current = %v, want %s unchanged", got, before)
	}
}

func TestGoingBackToTheCurrentRevisionWhileDeployingKeepsItsActivationTime(t *testing.T) {
	h := newHarness(t)
	d := h.newDeployed(deployment.StrategyRolling, `{}`, 2)
	before := h.activatedBefore(d.current)
	next := h.activate(d.id, 2, deployment.StrategyRolling, `{}`)
	h.settle(false, func() bool {
		return h.count(`SELECT count(*) FROM replicas WHERE revision_id = $1 AND state = 'creating'`, next) > 0
	})
	h.exec(`UPDATE deployments SET target_revision_id = $2 WHERE id = $1`, d.id, d.current)
	h.settle(true, func() bool { return h.depState(d.id) == "ready" })
	if got := h.activatedAt(d.current); got == nil || !got.Equal(before) {
		t.Fatalf("activated_at of the revision that stayed current = %v, want %s unchanged", got, before)
	}
	if at := h.activatedAt(next); at != nil {
		t.Fatalf("activated_at of the abandoned revision = %s, want NULL", at)
	}
}

func TestActivatingThePreviousRevisionAgainGivesItALaterActivationTime(t *testing.T) {
	h := newHarness(t)
	d := h.newDeployed(deployment.StrategyRolling, `{}`, 0)
	h.settle(true, func() bool { return h.depState(d.id) == "ready" })
	first := h.activatedAt(d.current)
	if first == nil {
		t.Fatal("activated_at of the first revision is NULL after it became current")
	}
	h.activate(d.id, 2, deployment.StrategyRolling, `{}`)
	h.settle(true, func() bool { return h.depState(d.id) == "ready" })
	h.exec(`UPDATE deployments SET target_revision_id = $2 WHERE id = $1`, d.id, d.current)
	h.settle(true, func() bool {
		return h.depState(d.id) == "ready" && h.text(`SELECT current_revision_id::text FROM replica_groups WHERE id = $1`, d.group) == d.current.String()
	})
	if again := h.activatedAt(d.current); again == nil || !again.After(*first) {
		t.Fatalf("activated_at after the revision became current again = %v, want a time after %s", again, first)
	}
}

func TestABlueGreenGivesTheActivationTimeAtTheSwitchOfThePrimaryGroup(t *testing.T) {
	h := newHarness(t)
	d := h.newDeployed(deployment.StrategyBlueGreen, `{}`, 2)
	before := h.activatedBefore(d.current)
	next := h.activate(d.id, 2, deployment.StrategyBlueGreen, `{}`)
	h.settle(true, func() bool {
		tg := h.targetGroup(d.id)
		return tg != uuid.Nil && h.text(`SELECT state FROM replica_groups WHERE id = $1`, tg) == "ready"
	})
	tg := h.targetGroup(d.id)
	for range 5 {
		h.round(true)
	}
	if at := h.activatedAt(next); at != nil {
		t.Fatalf("activated_at once the target group is ready = %s, want NULL before the switch", at)
	}
	h.exec(`UPDATE replica_groups SET traffic_weight = 100, traffic_weight_changed_at = now() WHERE id = $1`, tg)
	h.settle(true, func() bool { return h.depState(d.id) == "ready" })
	if got := h.text(`SELECT primary_replica_group_id::text FROM deployments WHERE id = $1`, d.id); got != tg.String() {
		t.Fatalf("primary group = %s, want the new group %s", got, tg)
	}
	at := h.activatedAt(next)
	if at == nil || !at.After(before) {
		t.Fatalf("activated_at of the new revision after the switch = %v, want a time after %s", at, before)
	}
	if got := h.activatedAt(d.current); got == nil || !got.Equal(before) {
		t.Fatalf("activated_at of the previous revision = %v, want %s unchanged", got, before)
	}
}

func TestABlueGreenRolledBackBeforeTheSwitchGivesNoActivationTime(t *testing.T) {
	h := newHarness(t)
	d := h.newDeployed(deployment.StrategyBlueGreen, `{}`, 2)
	before := h.activatedBefore(d.current)
	h.exec(`UPDATE deployments SET deploying_timeout_seconds = 1 WHERE id = $1`, d.id)
	next := h.activate(d.id, 2, deployment.StrategyBlueGreen, `{}`)
	h.settle(true, func() bool {
		tg := h.targetGroup(d.id)
		return tg != uuid.Nil && h.text(`SELECT state FROM replica_groups WHERE id = $1`, tg) == "ready"
	})
	h.exec(`UPDATE deployments SET state_changed_at = now() - interval '1 hour' WHERE id = $1`, d.id)
	h.settle(true, func() bool { return h.depState(d.id) == "ready" })
	if tg := h.targetGroup(d.id); tg != uuid.Nil {
		t.Fatalf("target group after the rollback = %s, want none", tg)
	}
	if at := h.activatedAt(next); at != nil {
		t.Fatalf("activated_at of the revision rolled back before the switch = %s, want NULL", at)
	}
	if got := h.activatedAt(d.current); got == nil || !got.Equal(before) {
		t.Fatalf("activated_at of the revision that stayed current = %v, want %s unchanged", got, before)
	}
}
