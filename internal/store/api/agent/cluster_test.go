package agentstore_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/store/common/groupcluster"
)

// cluster inserts an execution environment.
func (e *env) cluster(t *testing.T, name string) entity.ExecutionEnvironmentID {
	t.Helper()
	id := entity.NewID[entity.ExecutionEnvironmentKind](uuid.Must(uuid.NewV7()))
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO execution_environments (id, name, kind) VALUES ($1, $2, 'fake')`, id.UUID(), name); err != nil {
		t.Fatal(err)
	}
	return id
}

// inClusters puts an agent of the default group in the cluster agentIn and another group in the
// cluster groupIn; nil is none. It returns the agent and the other group.
func (e *env) inClusters(t *testing.T, agentIn, groupIn *entity.ExecutionEnvironmentID) (entity.AgentID, entity.ResourceGroupID) {
	t.Helper()
	other := e.resourceGroup(t, "other", false)
	if _, err := e.reporter.Report(t.Context(), report("agent-1", epoch())); err != nil {
		t.Fatal(err)
	}
	a := e.agentByName(t, "agent-1")
	for _, st := range []struct {
		sql     string
		cluster *entity.ExecutionEnvironmentID
		id      uuid.UUID
	}{
		{`UPDATE agents SET execution_environment_id = $1 WHERE id = $2`, agentIn, a.ID.UUID()},
		{`UPDATE resource_groups SET execution_environment_id = $1 WHERE id = $2`, groupIn, other.UUID()},
	} {
		if _, err := e.pool.Exec(t.Context(), st.sql, st.cluster, st.id); err != nil {
			t.Fatal(err)
		}
	}
	return a.ID, other
}

func TestMoveKeepsAnAgentInItsCluster(t *testing.T) {
	for name, tc := range map[string]struct {
		agent, group string
		refused      bool
	}{
		"another cluster":        {agent: "a", group: "b", refused: true},
		"only the agent has one": {agent: "a", refused: true},
		"only the group has one": {group: "a", refused: true},
		"the same cluster":       {agent: "a", group: "a"},
		"neither has one":        {},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			clusters := map[string]*entity.ExecutionEnvironmentID{"": nil}
			for _, n := range []string{"a", "b"} {
				id := e.cluster(t, n)
				clusters[n] = &id
			}
			id, other := e.inClusters(t, clusters[tc.agent], clusters[tc.group])
			if !tc.refused {
				res, err := e.store.Move(e.admin, agent.MoveInput{ID: id, ResourceGroupID: other, Policy: agent.PolicyTerminate})
				if err != nil || res.Agent.ResourceGroupID != other {
					t.Fatalf("Move = %+v, %v", res, err)
				}
				return
			}
			move := func(force bool) {
				t.Helper()
				_, err := e.store.Move(e.admin, agent.MoveInput{ID: id, ResourceGroupID: other, Policy: agent.PolicyTerminate, Force: force})
				if !errors.Is(err, errcode.Conflict) {
					t.Fatalf("Move with force %v = %v, want Conflict", force, err)
				}
			}
			move(false)
			session := e.holdBy(t, id, true)
			move(true)
			got, err := e.store.Get(e.admin, id)
			if err != nil || got.ResourceGroupID != e.group {
				t.Errorf("group of the agent = %v, %v, want %v", got.ResourceGroupID, err, e.group)
			}
			var desired string
			if err := e.pool.QueryRow(t.Context(), `SELECT desired_state FROM sessions WHERE id = $1`, session).Scan(&desired); err != nil {
				t.Fatal(err)
			}
			if desired != "running" {
				t.Errorf("desired state of the session = %q, want running", desired)
			}
		})
	}
}

var ErrGroupUsed = errors.New("the resource group has agents")

// changeCluster moves a group without an agent to the cluster, with the locks of the update of a
// resource group: the clusters, then the group.
func (e *env) changeCluster(group entity.ResourceGroupID, from, to entity.ExecutionEnvironmentID) func() error {
	return func() error {
		ctx := context.Background()
		return pgx.BeginFunc(ctx, e.pool, func(tx pgx.Tx) error {
			writer := groupcluster.New()
			if err := writer.LockClusters(ctx, tx, []entity.ExecutionEnvironmentID{from, to}, errcode.Update); err != nil {
				return err
			}
			if _, _, err := writer.Lock(ctx, tx, groupcluster.Selection{Group: group, Cluster: to}, errcode.Update); err != nil {
				return err
			}
			var used bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM agents WHERE resource_group_id = $1)`, group.UUID()).Scan(&used); err != nil {
				return err
			}
			if used {
				return ErrGroupUsed
			}
			if err := writer.Leave(ctx, tx, groupcluster.Selection{Group: group, Cluster: from}, errcode.Update); err != nil {
				return err
			}
			return writer.Set(ctx, tx, groupcluster.Selection{Group: group, Cluster: to}, errcode.Update)
		})
	}
}

// No agent is moved to a group whose cluster changes at the same time.
func TestAMoveAndAClusterChangeAtTheSameTime(t *testing.T) {
	for name, moveFirst := range map[string]bool{"move first": true, "change first": false} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			held, next := e.cluster(t, "a"), e.cluster(t, "b")
			id, other := e.inClusters(t, &held, &held)
			move := func() error {
				_, err := e.store.Move(e.admin, agent.MoveInput{ID: id, ResourceGroupID: other, Policy: agent.PolicyTerminate})
				return err
			}
			change := e.changeCluster(other, held, next)
			want := e.group
			if moveFirst {
				want = other
				got := e.race(t, "UPDATE OF resource_group_id ON agents", move, change)
				if got.first != nil || !errors.Is(got.second, ErrGroupUsed) {
					t.Fatalf("move = %v, change = %v, want nil and a refusal", got.first, got.second)
				}
			} else {
				got := e.race(t, "UPDATE ON resource_groups", change, move)
				if got.first != nil || !errors.Is(got.second, errcode.Conflict) {
					t.Fatalf("change = %v, move = %v, want nil and a conflict", got.first, got.second)
				}
			}
			got, err := e.store.Get(e.admin, id)
			if err != nil || got.ResourceGroupID != want {
				t.Errorf("group of the agent = %v, %v, want %v", got.ResourceGroupID, err, want)
			}
		})
	}
}
