package deploymentsrest_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
)

type replicaOps struct {
	*fakeOps
	replica deployment.Replica
	group   deployment.Group
}

func (f replicaOps) GetReplica(context.Context, deployment.ReplicaID) (deployment.Replica, error) {
	return f.replica, nil
}

func (f replicaOps) SearchReplicas(context.Context, entity.DeploymentID, deployment.Search[deployment.ReplicaFilter, deployment.ReplicaOrder]) (query.Result[deployment.Replica], error) {
	return query.Result[deployment.Replica]{Items: []deployment.Replica{f.replica}, Total: 1}, nil
}

func (f replicaOps) GetGroup(context.Context, deployment.ReplicaGroupID) (deployment.Group, error) {
	return f.group, nil
}

func replicaOf() deployment.Replica {
	return deployment.Replica{
		ID:             entity.NewID[deployment.ReplicaKind](uuid.Must(uuid.NewV7())),
		DeploymentID:   entity.NewID[entity.DeploymentKind](uuid.Must(uuid.NewV7())),
		ReplicaGroupID: entity.NewID[deployment.ReplicaGroupKind](uuid.Must(uuid.NewV7())),
		State:          deployment.ReplicaRunning, Traffic: deployment.TrafficActive,
		CreatedAt: time.Unix(1, 0).UTC(), UpdatedAt: time.Unix(2, 0).UTC(),
	}
}

func TestReplicaWithoutASessionAnswersItsObservedValues(t *testing.T) {
	replica := replicaOf()
	agent := entity.NewID[entity.AgentKind](uuid.Must(uuid.NewV7()))
	reason, started, ended := "Evicted", time.Unix(3, 0).UTC(), time.Unix(4, 0).UTC()
	replica.State = deployment.ReplicaTerminated
	replica.AgentID, replica.Reason, replica.StartedAt, replica.TerminatedAt = &agent, &reason, &started, &ended
	srv := serve(t, replicaOps{fakeOps: &fakeOps{}, replica: replica})

	want := map[string]any{
		"state": "terminated", "agent_id": agent.String(), "reason": reason, "session_id": nil,
		"started_at": "1970-01-01T00:00:03Z", "terminated_at": "1970-01-01T00:00:04Z",
	}
	check := func(got map[string]any) {
		t.Helper()
		for k, v := range want {
			if got[k] != v {
				t.Errorf("%s = %v, want %v", k, got[k], v)
			}
		}
	}
	status, got := do(t, http.MethodGet, srv.URL+"/api/v2/replicas/"+replica.ID.String(), nil)
	if status != http.StatusOK {
		t.Fatalf("get = %d %v", status, got)
	}
	check(got)
	status, got = do(t, http.MethodPost, srv.URL+"/api/v2/deployments/"+replica.DeploymentID.String()+"/replicas/search", map[string]any{})
	items, ok := got["items"].([]any)
	if status != http.StatusOK || !ok || len(items) != 1 {
		t.Fatalf("search = %d %v", status, got)
	}
	check(items[0].(map[string]any))
}

func TestReplicaOfASessionAnswersItsSession(t *testing.T) {
	replica := replicaOf()
	session := entity.NewID[entity.SessionKind](uuid.Must(uuid.NewV7()))
	replica.SessionID = &session
	srv := serve(t, replicaOps{fakeOps: &fakeOps{}, replica: replica})

	status, got := do(t, http.MethodGet, srv.URL+"/api/v2/replicas/"+replica.ID.String(), nil)
	if status != http.StatusOK || got["session_id"] != session.String() {
		t.Fatalf("get = %d %v", status, got)
	}
	for _, k := range []string{"agent_id", "reason", "started_at", "terminated_at"} {
		if got[k] != nil {
			t.Errorf("%s = %v, want null", k, got[k])
		}
	}
}

func TestReplicaGroupWithoutASessionGroup(t *testing.T) {
	group := deployment.Group{
		ID:           entity.NewID[deployment.ReplicaGroupKind](uuid.Must(uuid.NewV7())),
		DeploymentID: entity.NewID[entity.DeploymentKind](uuid.Must(uuid.NewV7())),
		State:        deployment.GroupReady,
	}
	srv := serve(t, replicaOps{fakeOps: &fakeOps{}, group: group})

	status, got := do(t, http.MethodGet, srv.URL+"/api/v2/replica-groups/"+group.ID.String(), nil)
	if status != http.StatusOK || got["id"] != group.ID.String() || got["session_group_id"] != nil {
		t.Fatalf("get = %d %v", status, got)
	}
}
