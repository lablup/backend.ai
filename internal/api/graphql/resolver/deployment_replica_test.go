package resolver_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/agentapi"
	"github.com/lablup/backend.ai/internal/api/domainapi"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/api/historyapi/historyapitest"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// someAgents answers the agents of readable, and no other as for a user without the READ.
type someAgents struct {
	agentapi.Ops
	readable entity.AgentID
}

func (f someAgents) BulkGet(_ context.Context, ids []entity.AgentID) (query.Partial[entity.AgentID, agent.Agent], error) {
	var out query.Partial[entity.AgentID, agent.Agent]
	for _, id := range ids {
		if id == f.readable {
			out.Successes = append(out.Successes, agent.Agent{ID: id})
			continue
		}
		out.Failed = append(out.Failed, query.Failure[entity.AgentID]{ID: id, Err: errors.New("denied")})
	}
	return out, nil
}

type fakeReplicaDeployments struct {
	*fakeDeployments
	replicas []deployment.Replica
	groups   []deployment.Group
}

func (f fakeReplicaDeployments) SearchReplicas(context.Context, entity.DeploymentID, deployment.Search[deployment.ReplicaFilter, deployment.ReplicaOrder]) (query.Result[deployment.Replica], error) {
	return query.Result[deployment.Replica]{Items: f.replicas, Total: len(f.replicas)}, nil
}

func (f fakeReplicaDeployments) SearchGroups(context.Context, entity.DeploymentID, deployment.Search[deployment.GroupFilter, deployment.GroupOrder]) (query.Result[deployment.Group], error) {
	return query.Result[deployment.Group]{Items: f.groups, Total: len(f.groups)}, nil
}

func TestDeploymentReplicasWithAndWithoutASession(t *testing.T) {
	agent := entity.NewID[entity.AgentKind](uuid.Must(uuid.NewV7()))
	session := entity.NewID[entity.SessionKind](uuid.Must(uuid.NewV7()))
	reason, started, ended := "Evicted", time.Unix(3, 0).UTC(), time.Unix(4, 0).UTC()
	replica := func() deployment.Replica {
		return deployment.Replica{
			ID:             entity.NewID[deployment.ReplicaKind](uuid.Must(uuid.NewV7())),
			ReplicaGroupID: entity.NewID[deployment.ReplicaGroupKind](uuid.Must(uuid.NewV7())),
			State:          deployment.ReplicaTerminated, Traffic: deployment.TrafficInactive,
		}
	}
	observed, ran := replica(), replica()
	observed.AgentID, observed.Reason, observed.StartedAt, observed.TerminatedAt = &agent, &reason, &started, &ended
	ran.State, ran.SessionID = deployment.ReplicaRunning, &session
	ops := fakeReplicaDeployments{
		fakeDeployments: newDeploymentFake(),
		replicas:        []deployment.Replica{observed, ran},
		groups: []deployment.Group{{
			ID:    entity.NewID[deployment.ReplicaGroupKind](uuid.Must(uuid.NewV7())),
			State: deployment.GroupReady,
		}},
	}
	h := deploymentHandler(t, ops)

	out := postDeployment(t, h, `query($id: UUID!) { deployment(id: $id) {
		replicas { items { state sessionId agentId reason startedAt terminatedAt } }
		replicaGroups { items { sessionGroupId } }
	} }`, map[string]any{"id": ops.row.ID.String()})
	if out["errors"] != nil {
		t.Fatalf("errors: %v", out["errors"])
	}
	got := out["data"].(map[string]any)["deployment"].(map[string]any)
	items := got["replicas"].(map[string]any)["items"].([]any)
	want := []map[string]any{
		{"state": "TERMINATED", "sessionId": nil, "agentId": agent.String(), "reason": reason,
			"startedAt": "1970-01-01T00:00:03Z", "terminatedAt": "1970-01-01T00:00:04Z"},
		{"state": "RUNNING", "sessionId": session.String(), "agentId": nil, "reason": nil, "startedAt": nil, "terminatedAt": nil},
	}
	if len(items) != len(want) {
		t.Fatalf("replicas = %v", items)
	}
	for i, w := range want {
		for k, v := range w {
			if got := items[i].(map[string]any)[k]; got != v {
				t.Errorf("replica %d %s = %v, want %v", i, k, got, v)
			}
		}
	}
	group := got["replicaGroups"].(map[string]any)["items"].([]any)[0].(map[string]any)
	if v, ok := group["sessionGroupId"]; !ok || v != nil {
		t.Errorf("sessionGroupId = %v, want null", v)
	}
}

func TestReplicaAgent(t *testing.T) {
	readable := entity.NewID[entity.AgentKind](uuid.Must(uuid.NewV7()))
	unreadable := entity.NewID[entity.AgentKind](uuid.Must(uuid.NewV7()))
	replica := func(id *entity.AgentID) deployment.Replica {
		return deployment.Replica{
			ID:      entity.NewID[deployment.ReplicaKind](uuid.Must(uuid.NewV7())),
			AgentID: id, State: deployment.ReplicaRunning, Traffic: deployment.TrafficActive,
		}
	}
	ops := fakeReplicaDeployments{
		fakeDeployments: newDeploymentFake(),
		replicas:        []deployment.Replica{replica(&readable), replica(nil), replica(&unreadable)},
	}
	res, err := resolver.New(domainapi.Stores{Domains: nilDomains{}, Registries: nilRegistries{}}, &historyapitest.Fake{})
	if err != nil {
		t.Fatal(err)
	}
	res.UseDeployments(ops)
	res.UseAgents(someAgents{readable: readable})
	h := resolver.NewHandler(gen.NewExecutableSchema(gen.Config{Resolvers: res}), validate.New(), res)

	out := postDeployment(t, h, `query($id: UUID!) { deployment(id: $id) { replicas { items { agentId agent { entityId } } } } }`,
		map[string]any{"id": ops.row.ID.String()})
	if out["errors"] != nil {
		t.Fatalf("errors: %v", out["errors"])
	}
	items := out["data"].(map[string]any)["deployment"].(map[string]any)["replicas"].(map[string]any)["items"].([]any)
	if len(items) != 3 {
		t.Fatalf("replicas = %v", items)
	}
	first := items[0].(map[string]any)
	if got, ok := first["agent"].(map[string]any); !ok || got["entityId"] != readable.String() {
		t.Errorf("agent of a readable agent = %v", first["agent"])
	}
	if got := items[1].(map[string]any); got["agentId"] != nil || got["agent"] != nil {
		t.Errorf("replica without an agent = %v", got)
	}
	if got := items[2].(map[string]any); got["agentId"] != unreadable.String() || got["agent"] != nil {
		t.Errorf("replica of an unreadable agent = %v", got)
	}
}
