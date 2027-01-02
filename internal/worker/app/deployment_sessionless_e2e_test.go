package app_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
)

// withoutSessionGroup takes the session group and the sessions from a replica group.
func (h *harness) withoutSessionGroup(group uuid.UUID) {
	h.exec(`UPDATE sessions SET replica_id = NULL WHERE replica_id IN (SELECT id FROM replicas WHERE replica_group_id = $1)`, group)
	h.exec(`UPDATE replica_groups SET session_group_id = NULL WHERE id = $1`, group)
}

// wantSessionGroupKept checks that the session group of a replica group is not deleted.
func (h *harness) wantSessionGroupKept(group uuid.UUID) {
	h.t.Helper()
	if n := h.count(`SELECT count(*) FROM session_groups s JOIN replica_groups g ON g.session_group_id = s.id
		WHERE g.id = $1 AND s.deleted_at IS NULL`, group); n != 1 {
		h.t.Fatalf("the session group of %s is deleted", group)
	}
}

func TestAGroupWithoutASessionGroupIsNotScaled(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	sessionless := h.newDeployed(deployment.StrategyRolling, `{}`, 1)
	later := h.newDeployed(deployment.StrategyRolling, `{}`, 1)
	h.withoutSessionGroup(sessionless.group)
	h.exec(`UPDATE replica_groups SET desired_current_replica_count = 2 WHERE id IN ($1, $2)`, sessionless.group, later.group)

	got, err := h.store.ScaleCandidates(h.ctx, deployment.GroupReady, deployment.Scan[deployment.ReplicaGroupKind]{
		Backoff: deployment.Backoff{Base: time.Second, Max: time.Minute}, Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].UUID() != later.group {
		t.Fatalf("candidates = %v, want the later group %s", got, later.group)
	}
	scaled, err := h.store.ScaleGroups(h.ctx, deployment.GroupReady, []deployment.ReplicaGroupID{
		entity.NewID[deployment.ReplicaGroupKind](sessionless.group)})
	if err != nil || len(scaled.Changed) != 0 {
		t.Fatalf("ScaleGroups = %+v, %v; want no change", scaled, err)
	}
	if n := h.count(`SELECT count(*) FROM replicas WHERE replica_group_id = $1`, sessionless.group); n != 1 {
		t.Fatalf("%d replicas, want 1", n)
	}
}

func TestATerminatingGroupWithoutASessionGroupEnds(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	sessionless := h.newDeployed(deployment.StrategyRolling, `{}`, 1)
	other := h.newDeployed(deployment.StrategyRolling, `{}`, 1)
	h.withoutSessionGroup(sessionless.group)
	h.exec(`UPDATE replicas SET state = 'terminated', traffic = 'inactive' WHERE replica_group_id = $1`, sessionless.group)
	h.exec(`UPDATE replica_groups SET state = 'terminating', desired_current_replica_count = 0, traffic_weight = 0 WHERE id = $1`, sessionless.group)

	moved, err := h.store.MoveGroups(h.ctx, deployment.GroupStep{
		Phase: deployment.PhaseFinishTerminating, From: deployment.GroupTerminating, To: deployment.GroupTerminated},
		[]deployment.ReplicaGroupID{entity.NewID[deployment.ReplicaGroupKind](sessionless.group)})
	if err != nil || len(moved) != 1 {
		t.Fatalf("MoveGroups = %v, %v; want the group", moved, err)
	}
	h.wantSessionGroupKept(other.group)
}

func TestAForcedTerminationEndsAGroupWithoutASessionGroup(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	sessionless := h.newDeployed(deployment.StrategyRolling, `{}`, 1)
	other := h.newDeployed(deployment.StrategyRolling, `{}`, 1)
	h.withoutSessionGroup(sessionless.group)
	h.exec(`UPDATE deployments SET desired_state = 'terminated', force_requested_at = now() WHERE id = $1`, sessionless.id)
	h.settle(false, func() bool { return h.depState(sessionless.id) == "terminated" })
	if n := h.count(`SELECT count(*) FROM replica_groups WHERE deployment_id = $1 AND state <> 'terminated'`, sessionless.id); n != 0 {
		t.Fatalf("%d replica groups remain", n)
	}
	h.wantSessionGroupKept(other.group)
}
