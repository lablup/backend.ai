//go:build integration

package integration

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
)

const (
	healthReplicas = 2
	// healthSettledAnswers is the number of answers in a row, one a second, of the remaining
	// replica after which the broken one is taken to be out of the address.
	healthSettledAnswers = 20
	// healthSamplesAfter is the number of requests after that.
	healthSamplesAfter = 20

	replicaRunning  = "running"
	trafficActive   = "active"
	trafficInactive = "inactive"
	healthHealthy   = "healthy"
	healthUnhealthy = "unhealthy"
)

// replicaStatus is what the scenario reads of a replica. The values are in lower case.
type replicaStatus struct {
	state, traffic, health string
}

func TestDeploymentHealth(t *testing.T) {
	for _, protocol := range []Protocol{ProtocolGraphQL, ProtocolREST} {
		t.Run(string(protocol), func(t *testing.T) {
			RunScenario(t, "deployment.health", protocol, func(t *testing.T, s *Scenario) {
				address := s.Address(t, AddressSetA)
				setup := s.Call(PhaseSetup)
				made := createAddressedDeployment(t, s, addressedDeploymentSpec{
					address: address, groupID: ingressGatewayGroupOfDomain(t, setup, address.Domain()), replicas: healthReplicas,
					revision: servingRevision{body: s.Name("it-health"), healthPath: breakableHealthPath, perReplica: true},
				})
				checked := deploymentTarget{s.Call(PhaseScenario), protocol, made.id}
				hosts := awaitReplicaHosts(t, address, made.subdomain, healthReplicas)
				healthy := replicaStatus{state: replicaRunning, traffic: trafficActive, health: healthHealthy}
				awaitReplicaStatuses(t, checked, []replicaStatus{healthy, healthy})

				res, err := address.Get(t.Context(), made.subdomain, breakReplicaPath, nil)
				if err != nil || res.Status != http.StatusOK {
					t.Fatalf("break a replica: %s", describeAnswer(res, err))
				}
				broken := strings.TrimSpace(string(res.Body))
				if !slices.Contains(hosts, broken) {
					t.Fatalf("broken replica = %q, want one of %v", broken, hosts)
				}
				remaining := hosts[0]
				if remaining == broken {
					remaining = hosts[1]
				}

				awaitOnlyAnswers(t, address, made.subdomain, remaining)
				unhealthy := replicaStatus{state: replicaRunning, traffic: trafficInactive, health: healthUnhealthy}
				awaitReplicaStatuses(t, checked, []replicaStatus{healthy, unhealthy})

				got := countAnswers(t, address, made.subdomain, healthSamplesAfter)
				if got[remaining] != healthSamplesAfter {
					t.Errorf("answers after the replica %s turned unhealthy = %v, want %d of %q",
						broken, got, healthSamplesAfter, remaining)
				}
			})
		})
	}
}

// awaitReplicaHosts requests the address until n replicas answered with their host names, which
// it returns. Every request has to answer 200.
func awaitReplicaHosts(t *testing.T, address *Address, subdomain string, n int) []string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), addressReadyTimeout)
	defer cancel()
	var hosts []string
	err := Wait(ctx, func(ctx context.Context) (bool, error) {
		for host := range countAnswers(t, address, subdomain, healthSamplesAfter) {
			if !slices.Contains(hosts, host) {
				hosts = append(hosts, host)
			}
		}
		return len(hosts) >= n, nil
	})
	if err != nil || len(hosts) != n {
		t.Fatalf("hosts that answered %s = %v, want %d: %v", subdomain, hosts, n, err)
	}
	return hosts
}

// awaitOnlyAnswers requests the address until healthSettledAnswers requests in a row answered
// the body. Every request has to answer 200.
func awaitOnlyAnswers(t *testing.T, address *Address, subdomain, body string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), addressReadyTimeout)
	defer cancel()
	streak := 0
	err := Wait(ctx, func(context.Context) (bool, error) {
		if countAnswers(t, address, subdomain, 1)[body] == 1 {
			streak++
		} else {
			streak = 0
		}
		return streak >= healthSettledAnswers, nil
	})
	if err != nil {
		t.Fatalf("%s did not answer only %q, last streak %d: %v", subdomain, body, streak, err)
	}
}

// awaitReplicaStatuses reads the replicas of the deployment until their statuses are the ones
// wanted, in any order.
func awaitReplicaStatuses(t *testing.T, d deploymentTarget, want []replicaStatus) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), addressReadyTimeout)
	defer cancel()
	order := func(a, b replicaStatus) int {
		return strings.Compare(a.state+a.traffic+a.health, b.state+b.traffic+b.health)
	}
	want = slices.SortedFunc(slices.Values(want), order)
	var last []replicaStatus
	err := Wait(ctx, func(ctx context.Context) (bool, error) {
		got, err := d.replicas(ctx)
		if err != nil {
			return false, err
		}
		slices.SortFunc(got, order)
		last = got
		return slices.Equal(got, want), nil
	})
	if err != nil {
		t.Fatalf("replicas of the deployment %s = %+v, want %+v: %v", d.id, last, want, err)
	}
}

func (d deploymentTarget) replicas(ctx context.Context) ([]replicaStatus, error) {
	var out []replicaStatus
	add := func(state, traffic, health string) {
		out = append(out, replicaStatus{state: strings.ToLower(state), traffic: strings.ToLower(traffic), health: strings.ToLower(health)})
	}
	if d.protocol == ProtocolGraphQL {
		var got struct {
			Replicas struct {
				Items []struct {
					State       string `json:"state"`
					Traffic     string `json:"traffic"`
					HealthState string `json:"healthState"`
				} `json:"items"`
			} `json:"replicas"`
		}
		err := d.c.GraphQL(ctx, Operation{
			Field:     "deployment",
			Query:     `query($id: UUID!) { deployment(id: $id) { replicas { items { state traffic healthState } } } }`,
			Variables: map[string]any{"id": d.id},
		}, &got)
		for _, item := range got.Replicas.Items {
			add(item.State, item.Traffic, item.HealthState)
		}
		return out, err
	}
	var got struct {
		Items []struct {
			State       string `json:"state"`
			Traffic     string `json:"traffic"`
			HealthState string `json:"health_state"`
		} `json:"items"`
	}
	route := Route{Method: http.MethodPost, Path: "/v2/deployments/{deployment_id}/replicas/search", Args: []string{d.id}}
	err := d.c.REST(ctx, route, map[string]any{}, &got)
	for _, item := range got.Items {
		add(item.State, item.Traffic, item.HealthState)
	}
	return out, err
}
