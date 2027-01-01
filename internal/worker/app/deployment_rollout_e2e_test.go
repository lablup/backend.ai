package app_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	replicamachine "github.com/lablup/backend.ai/internal/worker/machines/replica"
)

const hourlyCanary = `{"step_weight": 25, "step_interval_seconds": 3600}`

// rollout is a deployment with an applied ingress frontend whose target replica group is ready
// and has no traffic yet.
type rollout struct {
	*addressed
	old             deployed
	target          uuid.UUID
	frontend, group uuid.UUID
}

func newRollout(t *testing.T, strategy, settings string) *rollout {
	t.Helper()
	a := newAddressed(t)
	r := &rollout{addressed: a, old: a.newDeployed(strategy, settings, 2)}
	a.dep = r.old.id
	r.frontend, r.group = a.publish("public", "r"+tail()+".example.com")
	a.ingressGateway(r.group)
	a.pass()
	// Older than every ratio the tests move to the past.
	a.exec(`UPDATE ingress_frontends SET created_at = now() - interval '1 day' WHERE id = $1`, r.frontend)
	a.activate(a.dep, 2, strategy, settings)
	a.settle(true, func() bool {
		tg := a.targetGroup(a.dep)
		return tg != uuid.Nil && a.text(`SELECT state FROM replica_groups WHERE id = $1`, tg) == "ready"
	})
	r.target = a.targetGroup(a.dep)
	a.pass()
	a.wantState(r.frontend, "applied")
	return r
}

// another gives the backend of the frontend one more in another ingress gateway group.
func (a *addressed) another(frontend uuid.UUID) uuid.UUID {
	group := a.group("public", "z"+tail()+".example.com")
	a.ingressGateway(group)
	return a.scan(`INSERT INTO ingress_frontends (ingress_id, ingress_gateway_group_id, subdomain, port)
		SELECT ingress_id, $2, $3, 443 FROM ingress_frontends WHERE id = $1 RETURNING id`, frontend, group, "z"+tail())
}

func (a *addressed) wantState(frontend uuid.UUID, state string) {
	a.t.Helper()
	a.wantFrontend(frontend, state, "of the rollout")
}

// promote moves all the traffic to the target group, as the API does.
func (r *rollout) promote() {
	r.exec(`UPDATE replica_groups SET traffic_weight = CASE WHEN id = $2 THEN 100 ELSE 0 END, traffic_weight_changed_at = now()
		WHERE deployment_id = $1`, r.dep, r.target)
	r.pend(r.frontend)
}

// answer has the cluster serve the routes again and writes the frontend past its recheck time.
func (r *rollout) answer() {
	r.accept = true
	r.due(r.frontend)
	r.pass()
}

func (r *rollout) wantReplicas(group uuid.UUID, when string) {
	r.t.Helper()
	for range 5 {
		r.round(true)
		r.pass()
	}
	if got := r.text(`SELECT state FROM replica_groups WHERE id = $1`, group); got != "ready" {
		r.t.Fatalf("state of the replica group %s = %s, want ready", when, got)
	}
	if n := r.harness.count(`SELECT count(*) FROM replicas WHERE replica_group_id = $1 AND state = 'running'`, group); n != 2 {
		r.t.Fatalf("running replicas %s = %d, want 2", when, n)
	}
}

func (r *rollout) terminated(group uuid.UUID) func() bool {
	return func() bool {
		return r.text(`SELECT state FROM replica_groups WHERE id = $1`, group) == "terminated"
	}
}

// keepSkips makes the replica Machine of the rounds keep the skip of its label Actions.
func (h *harness) keepSkips() {
	h.t.Helper()
	m, err := replicamachine.New(h.store, nil, nil)
	if err != nil {
		h.t.Fatal(err)
	}
	asked := map[string][]entity.RuntimeID{}
	h.steps[2] = func() { runKeeping(h, m, asked) }
}

func TestThePreviousReplicasStayUntilTheRatioIsApplied(t *testing.T) {
	t.Parallel()
	for name, keep := range map[string]bool{"every scan": false, "label skips kept": true} {
		t.Run(name, func(t *testing.T) {
			r := newRollout(t, deployment.StrategyBlueGreen, `{}`)
			if keep {
				r.keepSkips()
			}
			r.accept = false
			r.promote()
			r.wantReplicas(r.old.group, "with the ratio not applied")
			r.wantState(r.frontend, "pending")

			r.answer()
			r.settle(true, r.terminated(r.old.group))
			r.settle(true, func() bool { return r.depState(r.dep) == "ready" })
		})
	}
}

func TestARollbackEndsTheNewReplicasAfterTheRatioIsApplied(t *testing.T) {
	t.Parallel()
	r := newRollout(t, deployment.StrategyCanary, hourlyCanary)
	r.exec(`UPDATE replica_groups SET state_changed_at = now() - interval '2 hours' WHERE id = $1`, r.target)
	r.pass()
	if w := r.weight(r.target); w != 25 {
		t.Fatalf("weight of the target group = %d, want 25", w)
	}

	// The cluster stops answering, and the deploying timeout still rolls the deployment back.
	r.accept = false
	r.exec(`UPDATE deployments SET deploying_timeout_seconds = 1, state_changed_at = now() - interval '1 hour' WHERE id = $1`, r.dep)
	r.wantReplicas(r.target, "with the ratio of the rollback not applied")
	if got, w := r.depState(r.dep), r.weight(r.old.group); got != "rolling_back" || w != 100 {
		t.Fatalf("state, weight of the previous group = %s, %d, want rolling_back, 100", got, w)
	}

	r.answer()
	r.settle(true, r.terminated(r.target))
	r.settle(true, func() bool { return r.depState(r.dep) == "ready" })
}

func TestARolloutDoesNotWaitForAFailedFrontendOrATermination(t *testing.T) {
	t.Parallel()
	t.Run("failed", func(t *testing.T) {
		a := newAddressed(t)
		settings := `{"auto_promote": true}`
		d := a.newDeployed(deployment.StrategyBlueGreen, settings, 2)
		a.dep = d.id
		// No ingress gateway of the group in the cluster.
		frontend, _ := a.publish("public", "s"+tail()+".example.com")
		a.pass()
		a.wantState(frontend, "failed")
		a.activate(a.dep, 2, deployment.StrategyBlueGreen, settings)
		for range 60 {
			a.round(true)
			a.pass()
		}
		a.wantState(frontend, "failed")
		if got := a.depState(a.dep); got != "ready" {
			t.Fatalf("state = %s, want ready", got)
		}
	})
	t.Run("terminated", func(t *testing.T) {
		r := newRollout(t, deployment.StrategyBlueGreen, `{}`)
		r.exec(`UPDATE deployments SET desired_state = 'terminated' WHERE id = $1`, r.dep)
		// The rounds write no address, so the frontend stays pending.
		r.settle(true, func() bool { return r.depState(r.dep) == "terminated" })
		r.wantState(r.frontend, "pending")
	})
}

// step is a canary rollout whose first step is written and not yet applied.
func step(t *testing.T) *rollout {
	t.Helper()
	r := newRollout(t, deployment.StrategyCanary, hourlyCanary)
	r.accept = false
	r.exec(`UPDATE replica_groups SET state_changed_at = now() - interval '2 hours' WHERE id = $1`, r.target)
	r.pass()
	r.wantWeight(25, "after the first interval")
	r.wantState(r.frontend, "pending")
	return r
}

func (r *rollout) wantWeight(want int, when string) {
	r.t.Helper()
	if w := r.weight(r.target); w != want {
		r.t.Fatalf("weight of the target group %s = %d, want %d", when, w, want)
	}
}

// ago moves the write of the ratio and, when it has one, the time it was applied to the past.
func (r *rollout) ago(written, applied string) {
	r.exec(`UPDATE replica_groups SET traffic_weight_changed_at = now() - $2::interval
		WHERE deployment_id = $1 AND traffic_weight_changed_at IS NOT NULL`, r.dep, written)
	r.exec(`UPDATE deployments SET traffic_applied_at = now() - $2::interval WHERE id = $1 AND traffic_applied_at IS NOT NULL`, r.dep, applied)
}

func (r *rollout) appliedAt() string {
	return r.text(`SELECT coalesce(traffic_applied_at::text, '') FROM deployments WHERE id = $1`, r.dep)
}

func TestTheTimeToTheNextStepCountsFromTheAppliedRatio(t *testing.T) {
	t.Parallel()
	r := step(t)
	before := r.appliedAt()
	r.ago("3 hours", "3 hours")
	r.round(true)
	r.pass()
	r.wantWeight(25, "with the ratio not applied")

	r.answer()
	if r.appliedAt() == before {
		t.Fatal("the time the ratio was applied was not recorded")
	}
	r.round(true)
	r.pass()
	r.wantWeight(25, "within the interval from the applied ratio")

	// A change of the name during the step does not start the time again.
	r.ago("31 minutes", "30 minutes")
	recorded := r.appliedAt()
	r.exec(`UPDATE ingress_frontends SET subdomain = $2, state = 'pending', failure_reason = NULL, changed_at = now() WHERE id = $1`,
		r.frontend, "n"+tail())
	r.pass()
	r.wantState(r.frontend, "applied")
	if got := r.appliedAt(); got != recorded {
		t.Fatalf("applied time after a change of the name = %s, want %s", got, recorded)
	}

	r.ago("2 hours", "90 minutes")
	r.round(true)
	r.wantWeight(50, "after the interval")
}

func TestTheAppliedRatioWaitsForEveryFrontend(t *testing.T) {
	t.Parallel()
	r := step(t)
	second := r.another(r.frontend)
	r.ago("2 hours", "2 hours")
	r.applied(r.frontend)
	r.round(true)
	r.wantWeight(25, "with one of two frontends waiting")

	// A release of the waiting one: the time counts from it.
	r.exec(`UPDATE ingress_frontends SET state = 'releasing', changed_at = now() WHERE id = $1`, second)
	r.round(true)
	r.wantWeight(25, "within the interval from the release")
	r.exec(`UPDATE ingress_frontends SET changed_at = now() - interval '2 hours' WHERE ingress_id IN
		(SELECT ingress_id FROM ingress_backends WHERE entity_id = $1)`, r.dep)
	r.accept = false
	r.round(true)
	r.wantWeight(50, "after the interval from the release")

	// One added after the ratio was applied blocks the step, and leaves the time.
	r.answer()
	third := r.another(r.frontend)
	r.ago("3 hours", "2 hours")
	recorded := r.appliedAt()
	r.round(true)
	r.wantWeight(50, "with an added frontend waiting")
	r.accept = true
	r.due(third)
	// The shift of this pass comes before the write of the frontend, so it does not step.
	r.pass()
	r.wantState(third, "applied")
	r.wantWeight(50, "in the pass that applies the added frontend")
	if got := r.appliedAt(); got != recorded {
		t.Fatalf("applied time after an added frontend = %s, want %s", got, recorded)
	}
	r.round(true)
	r.wantWeight(75, "once the added frontend is applied")
}

func TestARatioWrittenWithNoFrontendCountsFromItsWrite(t *testing.T) {
	t.Parallel()
	a := newAddressed(t)
	d, target := a.canary()
	a.exec(`UPDATE replica_groups SET state_changed_at = now() - interval '2 hours' WHERE id = $1`, target)
	a.round(true)
	a.dep = d.id
	frontend, group := a.publish("public", "w"+tail()+".example.com")
	a.ingressGateway(group)
	a.pass()
	a.wantState(frontend, "applied")
	got := a.text(`SELECT (d.traffic_applied_at = (SELECT max(g.traffic_weight_changed_at) FROM replica_groups g
		WHERE g.deployment_id = d.id))::text FROM deployments d WHERE d.id = $1`, d.id)
	if got != "true" {
		t.Fatalf("applied time is the time of the write = %s, want true", got)
	}
}

func TestAnEnvironmentThatDoesNotAnswerIsReadAgainForOneAddressOfAScan(t *testing.T) {
	t.Parallel()
	a := newAddressed(t)
	a.accept = false
	first, group := a.publish("public", "u"+tail()+".example.com")
	a.ingressGateway(group)
	second := a.another(first)
	a.pass()
	a.wantState(first, "pending")
	a.wantState(second, "pending")
	if got := []int{a.reads[first], a.reads[second]}; min(got[0], got[1]) != 1 || max(got[0], got[1]) != 3 {
		t.Fatalf("reads of the two routes = %v, want 3 of one and 1 of the other", got)
	}
}

// A ratio written after a wait for the lock is later than the time the ratio before was recorded
// applied during that wait.
func TestAStepIsWrittenAtTheTimeAfterTheLock(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	d, target := h.canary()
	h.exec(`UPDATE replica_groups SET state_changed_at = now() - interval '2 hours' WHERE id = $1`, target)

	// Holds the lock of the deployment, as the record of the addresses does.
	record, err := h.pool.Begin(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = record.Rollback(h.ctx) }()
	if _, err := record.Exec(h.ctx, `SELECT id FROM deployments WHERE id = $1 FOR NO KEY UPDATE`, d.id); err != nil {
		t.Fatal(err)
	}
	shifted := make(chan error, 1)
	go func() {
		out, err := h.store.ShiftTraffic(h.ctx, []entity.DeploymentID{entity.NewID[entity.DeploymentKind](d.id)})
		if err == nil && len(out.Moved) != 1 {
			err = fmt.Errorf("moved = %v", out.Moved)
		}
		shifted <- err
	}()
	for start := time.Now(); h.count(`SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`) == 0; {
		if time.Since(start) > 10*time.Second {
			t.Fatal("the step did not wait for the lock")
		}
		time.Sleep(10 * time.Millisecond)
	}
	// The step records its own ratio applied, with no frontend to wait for, so the time of the
	// ratio before is kept here.
	var recorded time.Time
	if err := record.QueryRow(h.ctx, `UPDATE deployments SET traffic_applied_at = clock_timestamp() WHERE id = $1
		RETURNING traffic_applied_at`, d.id).Scan(&recorded); err != nil {
		t.Fatal(err)
	}
	if err := record.Commit(h.ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-shifted; err != nil {
		t.Fatal(err)
	}
	if n := h.count(`SELECT count(*) FROM replica_groups WHERE id = $1 AND traffic_weight_changed_at > $2`, target, recorded); n != 1 {
		t.Fatal("the new ratio reads as applied")
	}
}

func TestAWrittenAddressIsReadAgainUntilTheClusterAnswers(t *testing.T) {
	t.Parallel()
	a := newAddressed(t)
	a.accept, a.answerAt = false, 3
	frontend, group := a.publish("public", "x"+tail()+".example.com")
	a.ingressGateway(group)
	a.pass()
	a.wantState(frontend, "applied")

	a.answerAt = 0
	a.pend(frontend)
	a.exec(`UPDATE ingress_frontends SET subdomain = $2 WHERE id = $1`, frontend, "y"+tail())
	before := a.reads[frontend]
	a.pass()
	a.wantState(frontend, "pending")
	if n := a.reads[frontend] - before; n != 3 {
		t.Fatalf("reads of a route the cluster does not answer for = %d, want 3", n)
	}
}
