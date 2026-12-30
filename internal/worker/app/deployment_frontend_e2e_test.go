package app_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
)

// frontend gives the deployment an ingress frontend. The harness connection skips the foreign
// keys, so it needs no ingress gateway group.
func (h *harness) frontend(dep uuid.UUID) uuid.UUID {
	backend := h.scan(`WITH i AS (INSERT INTO ingresses (entity_type, entity_id) VALUES ('deployment', $1) RETURNING id, entity_type, entity_id)
		INSERT INTO ingress_backends (entity_type, entity_id, ingress_id) SELECT entity_type, entity_id, id FROM i RETURNING id`, dep)
	return h.scan(`INSERT INTO ingress_frontends (ingress_backend_id, ingress_gateway_group_id, subdomain, port)
		VALUES ($1, gen_random_uuid(), $2, 443) RETURNING id`, backend, "a"+tail())
}

// applied marks the frontend as the worker does once its address is written.
func (h *harness) applied(frontend uuid.UUID) {
	h.exec(`UPDATE ingress_frontends SET state = 'applied' WHERE id = $1`, frontend)
}

func (h *harness) wantFrontend(frontend uuid.UUID, state, when string) {
	h.t.Helper()
	if got := h.text(`SELECT state FROM ingress_frontends WHERE id = $1`, frontend); got != state {
		h.t.Fatalf("state of the frontend %s = %s, want %s", when, got, state)
	}
}

// endSession ends the session of one running replica of the group.
func (h *harness) endSession(group uuid.UUID) {
	h.exec(`UPDATE sessions SET state = 'terminated', terminated_at = now() WHERE replica_id =
		(SELECT id FROM replicas WHERE replica_group_id = $1 AND state = 'running' LIMIT 1)`, group)
}

// canary makes a canary rollout whose target group is ready and has no traffic yet, and whose
// traffic does not move by itself for an hour.
func (h *harness) canary() (deployed, uuid.UUID) {
	settings := `{"step_weight": 25, "step_interval_seconds": 3600}`
	d := h.newDeployed(deployment.StrategyCanary, settings, 2)
	h.activate(d.id, 2, deployment.StrategyCanary, settings)
	h.settle(true, func() bool {
		tg := h.targetGroup(d.id)
		return tg != uuid.Nil && h.text(`SELECT state FROM replica_groups WHERE id = $1`, tg) == "ready"
	})
	return d, h.targetGroup(d.id)
}

func TestARolloutPendsTheFrontendsWhenItsGroupsOrTheirRatioChange(t *testing.T) {
	h := newHarness(t)
	settings := `{"step_weight": 25, "step_interval_seconds": 3600}`
	d := h.newDeployed(deployment.StrategyCanary, settings, 2)
	frontend := h.frontend(d.id)
	h.applied(frontend)

	h.activate(d.id, 2, deployment.StrategyCanary, settings)
	h.settle(false, func() bool { return h.targetGroup(d.id) != uuid.Nil })
	h.wantFrontend(frontend, "pending", "after the target group is made")

	replicas := func(state string) int {
		return h.count(`SELECT count(*) FROM replicas WHERE replica_group_id = $1 AND state = $2`, h.targetGroup(d.id), state)
	}
	h.settle(false, func() bool { return replicas("creating") > 0 })
	h.applied(frontend)
	h.settle(true, func() bool { return replicas("running") > 0 })
	h.wantFrontend(frontend, "pending", "after a replica takes traffic")

	h.settle(true, func() bool {
		tg := h.targetGroup(d.id)
		return h.text(`SELECT state FROM replica_groups WHERE id = $1`, tg) == "ready"
	})
	tg := h.targetGroup(d.id)
	h.applied(frontend)
	h.round(true)
	h.wantFrontend(frontend, "applied", "with no change within the interval")

	// The interval passes since the frontend was applied too.
	h.exec(`UPDATE ingress_frontends SET changed_at = now() - interval '2 hours' WHERE id = $1`, frontend)
	h.exec(`UPDATE replica_groups SET state_changed_at = now() - interval '2 hours', traffic_weight_changed_at = now() - interval '2 hours' WHERE id = $1`, tg)
	h.round(true)
	if w := h.weight(tg); w != 25 {
		t.Fatalf("weight of the target group = %d, want 25", w)
	}
	h.wantFrontend(frontend, "pending", "after the traffic moves")

	h.applied(frontend)
	h.exec(`UPDATE deployments SET state = 'rolling_back' WHERE id = $1`, d.id)
	if _, err := h.store.RollbackTraffic(h.ctx, []entity.DeploymentID{entity.NewID[entity.DeploymentKind](d.id)}); err != nil {
		t.Fatal(err)
	}
	if w := h.weight(d.group); w != 100 {
		t.Fatalf("weight of the primary group = %d, want 100", w)
	}
	h.wantFrontend(frontend, "pending", "after the rollback")
}

func TestAReplicaThatStopsTakingTrafficPendsTheFrontendsInARollout(t *testing.T) {
	h := newHarness(t)
	d, _ := h.canary()
	frontend := h.frontend(d.id)

	serving := func() int {
		return h.count(`SELECT count(*) FROM replicas WHERE replica_group_id = $1 AND state = 'running' AND traffic = 'active'`, d.group)
	}
	h.applied(frontend)
	h.exec(`UPDATE deployments SET replica_count = 1 WHERE id = $1`, d.id)
	h.settle(false, func() bool { return serving() == 1 })
	h.wantFrontend(frontend, "pending", "after a rollout is scaled down")

	h.applied(frontend)
	h.endSession(d.group)
	h.round(false)
	if n := serving(); n != 0 {
		t.Fatalf("serving replicas of the primary group = %d, want 0", n)
	}
	h.wantFrontend(frontend, "pending", "after a replica of a rollout ends")
}

func TestReplicasOutsideARolloutLeaveTheFrontendsApplied(t *testing.T) {
	h := newHarness(t)
	d := h.newDeployed(deployment.StrategyRolling, `{}`, 2)
	frontend := h.frontend(d.id)
	h.applied(frontend)

	h.endSession(d.group)
	h.round(false)
	// The failure of the replica backs off the scaling of its group: age it past the backoff.
	h.exec(`UPDATE transition_history SET updated_at = now() - interval '1 hour' WHERE target_id = $1 AND result = 'failure'`, d.group)
	h.settle(true, func() bool {
		return h.count(`SELECT count(*) FROM replicas WHERE replica_group_id = $1 AND state = 'running' AND traffic = 'active'`, d.group) == 2 &&
			h.count(`SELECT count(*) FROM replicas WHERE replica_group_id = $1 AND state = 'terminating'`, d.group) == 0
	})
	h.wantFrontend(frontend, "applied", "after a replica is replaced")
}

func TestTheTerminationOfADeploymentPendsItsFrontendsButNotTheReleasingOnes(t *testing.T) {
	h := newHarness(t)
	d := h.newDeployed(deployment.StrategyRolling, `{}`, 2)
	frontend := h.frontend(d.id)
	h.applied(frontend)
	other := h.newDeployed(deployment.StrategyRolling, `{}`, 1)
	untouched := h.frontend(other.id)
	h.applied(untouched)
	releasing := h.scan(`INSERT INTO ingress_frontends (ingress_backend_id, ingress_gateway_group_id, subdomain, port, state)
		SELECT ingress_backend_id, gen_random_uuid(), 'old', 443, 'releasing' FROM ingress_frontends WHERE id = $1 RETURNING id`, frontend)

	h.exec(`UPDATE deployments SET desired_state = 'terminated' WHERE id = $1`, d.id)
	h.settle(false, func() bool {
		return h.text(`SELECT state FROM replica_groups WHERE id = $1`, d.group) != "ready"
	})
	h.wantFrontend(frontend, "pending", "after the groups begin to terminate")
	h.wantFrontend(releasing, "releasing", "of one being released")
	h.wantFrontend(untouched, "applied", "of another deployment")
}
