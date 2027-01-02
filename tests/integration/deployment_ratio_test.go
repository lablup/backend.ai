//go:build integration

package integration

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

const (
	ratioStrategy = "blue_green"
	// ratioTargetWeight is the share of the target revision. It is not a half, so that weights
	// swapped between the revisions fail.
	ratioTargetWeight = 30
	// ratioSamples requests at a weight of 30 give the target 120 answers on average with a
	// standard deviation of 9.2. The range is more than 5 of them to each side, which a correct
	// server leaves with a probability under 1e-6, and it excludes weights of 10, 50 and 70.
	ratioSamples   = 400
	ratioTargetMin = 70
	ratioTargetMax = 170
	// ratioSamplesBefore is the number of requests before the weight is raised.
	ratioSamplesBefore = 50
	// ratioDeployingTimeout covers the wait for a manual promotion, which counts as deploying.
	ratioDeployingTimeout = 1800
)

func TestDeploymentSetRatio(t *testing.T) {
	for _, protocol := range []Protocol{ProtocolGraphQL, ProtocolREST} {
		t.Run(string(protocol), func(t *testing.T) {
			RunScenario(t, "deployment.set-ratio", protocol, func(t *testing.T, s *Scenario) {
				address := s.Address(t, AddressSetA)
				setup := s.Call(PhaseSetup)
				first := servingRevision{body: s.Name("it-rev1"), healthPath: servingHealthPath}
				second := servingRevision{body: s.Name("it-rev2"), healthPath: servingHealthPath}
				made := createAddressedDeployment(t, s, addressedDeploymentSpec{
					address: address, groupID: ingressGatewayGroupOfDomain(t, setup, address.Domain()), revision: first, replicas: 1,
					strategy: ratioStrategy, strategySettings: map[string]any{"auto_promote": false},
					deployingTimeoutSeconds: ratioDeployingTimeout,
				})
				added := deploymentTarget{setup, ProtocolREST, made.id}.addRevisionOf(t, second.input(ProtocolREST, made.image))

				checked := deploymentTarget{s.Call(PhaseScenario), protocol, made.id}
				checked.activate(t, added)
				group := checked.waitTargetGroupReady(t)
				frontend := frontendAPI{c: setup, protocol: ProtocolREST}
				awaitMovedFrontend(t, frontend, made.frontendID)
				before := countAnswers(t, address, made.subdomain, ratioSamplesBefore)
				if before[first.body] != ratioSamplesBefore {
					t.Fatalf("answers before the weight = %v, want %d of %q", before, ratioSamplesBefore, first.body)
				}

				checked.setWeight(t, group, ratioTargetWeight)
				awaitMovedFrontend(t, frontend, made.frontendID)
				// The gateway may take the applied route a moment later.
				awaitAddressBody(t, address, made.subdomain, second.body)
				got := countAnswers(t, address, made.subdomain, ratioSamples)
				target := got[second.body]
				if got[first.body]+target != ratioSamples || target < ratioTargetMin || target > ratioTargetMax {
					t.Errorf("answers at weight %d = %v, want %d to %d of %q and the rest of %q",
						ratioTargetWeight, got, ratioTargetMin, ratioTargetMax, second.body, first.body)
				}
			})
		})
	}
}

// waitTargetGroupReady waits until the target replica group of the deployment is ready and
// returns its id.
func (d deploymentTarget) waitTargetGroupReady(t *testing.T) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), deploymentReadyTimeout)
	defer cancel()
	var group, state string
	err := Wait(ctx, func(ctx context.Context) (bool, error) {
		got, err := d.read(ctx)
		if err != nil || got.targetGroupID == "" {
			return false, err
		}
		group = got.targetGroupID
		state, err = d.groupState(ctx, group)
		return state == "ready", err
	})
	if err != nil {
		t.Fatalf("the target replica group %q of the deployment %s is not ready, state %q: %v", group, d.id, state, err)
	}
	return group
}

func (d deploymentTarget) groupState(ctx context.Context, id string) (string, error) {
	var got struct {
		State string `json:"state"`
	}
	var err error
	switch d.protocol {
	case ProtocolGraphQL:
		err = d.c.GraphQL(ctx, Operation{
			Field:     "replicaGroup",
			Query:     `query($id: UUID!) { replicaGroup(id: $id) { state } }`,
			Variables: map[string]any{"id": id},
		}, &got)
	case ProtocolREST:
		err = d.c.REST(ctx, Route{Method: http.MethodGet, Path: "/v2/replica-groups/{replica_group_id}", Args: []string{id}}, nil, &got)
	}
	return strings.ToLower(got.State), err
}

// setWeight sets the traffic weight of the replica group.
func (d deploymentTarget) setWeight(t *testing.T, group string, weight int) {
	t.Helper()
	var err error
	switch d.protocol {
	case ProtocolGraphQL:
		err = d.c.GraphQL(t.Context(), Operation{
			Field:     "updateReplicaGroup",
			Query:     `mutation($id: UUID!, $input: UpdateReplicaGroupInput!) { updateReplicaGroup(id: $id, input: $input) { trafficWeight } }`,
			Variables: map[string]any{"id": group, "input": map[string]any{"trafficWeight": weight}},
		}, nil)
	case ProtocolREST:
		route := Route{Method: http.MethodPatch, Path: "/v2/replica-groups/{replica_group_id}", Args: []string{group}}
		err = d.c.REST(t.Context(), route, map[string]any{"traffic_weight": weight}, nil)
	}
	if err != nil {
		t.Fatal(err)
	}
}
