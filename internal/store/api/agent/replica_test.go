package agentstore_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// replicaOn inserts a deployment of the default resource group with a replica without a session
// of the state on the agent, and returns the ids of both.
func (e *env) replicaOn(t *testing.T, id entity.AgentID, state string) (deployment, replica uuid.UUID) {
	t.Helper()
	deployment, replica = uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	traffic := "inactive"
	if state == "running" {
		traffic = "active"
	}
	err := pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error {
		// The rows name a project, a group and a revision that are not rows of the database.
		if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		if _, err := tx.Exec(t.Context(), `INSERT INTO deployments (id, name, project_id, domain_id, resource_group_id, owner_id, creator_id, state, desired_state, replica_count, state_changed_at, updated_at)
			VALUES ($1, 'd', uuid_generate_v7(), uuid_generate_v7(), $2, uuid_generate_v7(), uuid_generate_v7(), 'ready', 'ready', 1, now(), now())`, deployment, e.group.UUID()); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), `INSERT INTO replicas (id, deployment_id, replica_group_id, revision_id, state, state_changed_at, traffic, runtime_id, agent_id)
			VALUES ($1, $2, uuid_generate_v7(), uuid_generate_v7(), $3, now(), $5, 'pod', $4)`, replica, deployment, state, id.UUID(), traffic)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return deployment, replica
}

func TestMoveRefusesAgentThatRunsAReplica(t *testing.T) {
	e := newEnv(t)
	other := e.resourceGroup(t, "other", false)
	if _, err := e.reporter.Report(t.Context(), report("agent-1", epoch())); err != nil {
		t.Fatal(err)
	}
	a := e.agentByName(t, "agent-1")
	deployment, replica := e.replicaOn(t, a.ID, "running")
	for _, force := range []bool{false, true} {
		_, err := e.store.Move(e.admin, agent.MoveInput{ID: a.ID, ResourceGroupID: other, Policy: agent.PolicyTerminate, Force: force})
		if !errors.Is(err, errcode.Conflict) || !strings.Contains(err.Error(), deployment.String()) {
			t.Fatalf("Move with force %t = %v, want Conflict naming deployment %s", force, err, deployment)
		}
	}
	if _, err := e.pool.Exec(t.Context(), `UPDATE replicas SET state = 'terminated', traffic = 'inactive' WHERE id = $1`, replica); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Move(e.admin, agent.MoveInput{ID: a.ID, ResourceGroupID: other, Policy: agent.PolicyTerminate}); err != nil {
		t.Fatalf("Move with an ended replica: %v", err)
	}
}

// A replica that refers to the agent, ended or not, or has a record of one of its devices,
// refuses the purge as a kernel does.
func TestPurgeRefusesAgentAReplicaRefersTo(t *testing.T) {
	for name, byDevice := range map[string]bool{"agent": false, "device": true} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			if _, err := e.reporter.Report(t.Context(), report("agent-1", epoch())); err != nil {
				t.Fatal(err)
			}
			a := e.agentByName(t, "agent-1")
			if _, err := e.pool.Exec(t.Context(), `UPDATE runtime_objects SET observed_state = 'lost' WHERE target_id = $1`, a.ID.UUID()); err != nil {
				t.Fatal(err)
			}
			_, replica := e.replicaOn(t, a.ID, "terminated")
			if byDevice {
				if _, err := e.pool.Exec(t.Context(), `WITH d AS (INSERT INTO agent_devices (agent_id, driver, pool, device_name, memory)
					VALUES ($1, 'gpu', 'p', 'd0', 100) RETURNING id)
					INSERT INTO kernel_devices (replica_id, agent_device_id, memory) SELECT $2, id, 100 FROM d`, a.ID.UUID(), replica); err != nil {
					t.Fatal(err)
				}
				if _, err := e.pool.Exec(t.Context(), `UPDATE replicas SET agent_id = NULL WHERE id = $1`, replica); err != nil {
					t.Fatal(err)
				}
			}
			_, err := e.store.Purge(e.admin, a.ID)
			if !errors.Is(err, errcode.Conflict) || !strings.Contains(err.Error(), "1 replicas still refer to the agent") {
				t.Fatalf("Purge = %v, want Conflict naming 1 replica", err)
			}
		})
	}
}
