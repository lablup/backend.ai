package app_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	workerdeployment "github.com/lablup/backend.ai/internal/store/worker/deployment"
	workersession "github.com/lablup/backend.ai/internal/store/worker/session"
)

// limitContents judges the numbers as the sessions do and makes an empty container.
type limitContents struct{ *workersession.ReplicaSessions }

func (limitContents) Container(context.Context, pgx.Tx, entity.DeploymentID, deployment.ReplicaSession) (deployment.ContainerResult, error) {
	return deployment.ContainerResult{}, nil
}

type placingFake struct{ id entity.ExecutionEnvironmentID }

func (p placingFake) PlacingEnvironments() ([]entity.ExecutionEnvironmentID, bool) {
	return []entity.ExecutionEnvironmentID{p.id}, true
}

func TestAReplicaGroupPastTheLimitsKeepsItsApprovedNumberAndRecordsWhy(t *testing.T) {
	env := entity.NewID[entity.ExecutionEnvironmentKind](uuid.Must(uuid.NewV7()))
	h := newHarnessCollab(t, workerdeployment.Collaborators{
		Sessions: fakeSessions{}, Contents: limitContents{workersession.NewReplicaSessions()}, Environments: placingFake{id: env},
	})
	h.exec(`INSERT INTO execution_environments (id, name, kind) VALUES ($1, $2, 'fake')`, env, "env"+tail())
	h.exec(`UPDATE resource_groups SET execution_environment_id = $2 WHERE id = $1`, h.rg, env)
	slot := h.scan(`SELECT id FROM resource_slot_types WHERE slot_name = 'cpu'`)
	policy := h.scan(`INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id`)
	h.exec(`INSERT INTO resource_policy_slots (resource_policy_id, resource_slot_type_id, limit_type, quantity) VALUES ($1, $2, 'total', 3)`, policy, slot)
	h.exec(`UPDATE projects SET resource_policy_id = $2 WHERE id = $1`, h.proj, policy)

	group := func(replicas int) uuid.UUID {
		d := h.newDeployed("rolling", `{}`, 0)
		h.exec(`UPDATE deployment_revisions SET content_complete = true WHERE id = $1`, d.current)
		h.exec(`INSERT INTO deployment_revision_resource_slots (deployment_revision_id, resource_slot_type_id, quantity) VALUES ($1, $2, 1)`, d.current, slot)
		h.exec(`UPDATE deployments SET replica_count = $2 WHERE id = $1`, d.id, replicas)
		h.exec(`UPDATE replica_groups SET current_revision_id = $2, desired_current_replica_count = $3 WHERE id = $1`, d.group, d.current, replicas)
		return d.group
	}
	approved := func(id uuid.UUID) int {
		return h.count(`SELECT approved_replica_count FROM replica_groups WHERE id = $1`, id)
	}
	plan := func(id uuid.UUID) (deployment.GroupApplies, error) {
		return h.store.PlanApplies(h.ctx, deployment.GroupReady, []deployment.ReplicaGroupID{entity.NewID[deployment.ReplicaGroupKind](id)})
	}

	big := group(4)
	got, err := plan(big)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Applies) != 0 || len(got.Refused) != 1 || approved(big) != 0 {
		t.Fatalf("applies = %+v, approved = %d, want a refusal", got, approved(big))
	}
	if n := h.count(`SELECT count(*) FROM transition_history WHERE target_id = $1 AND result = 'failure' AND error_code = $2`, big, deployment.CodeGroupLimit); n != 1 {
		t.Errorf("failure rows = %d, want 1", n)
	}

	// Two deployments grow at once: one is approved.
	groups := []uuid.UUID{group(2), group(2)}
	start := make(chan struct{})
	results := make(chan error, len(groups))
	for _, id := range groups {
		go func() {
			<-start
			_, err := plan(id)
			results <- err
		}()
	}
	close(start)
	for range groups {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	if total := approved(groups[0]) + approved(groups[1]); total != 2 {
		t.Errorf("approved = %d, want 2", total)
	}
}
