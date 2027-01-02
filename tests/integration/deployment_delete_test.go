//go:build integration

package integration

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/errcode"
)

func TestDeploymentDelete(t *testing.T) {
	for _, protocol := range []Protocol{ProtocolGraphQL, ProtocolREST} {
		t.Run(string(protocol), func(t *testing.T) {
			RunScenario(t, "deployment.delete", protocol, func(t *testing.T, s *Scenario) {
				address := s.Address(t, AddressSetA)
				setup := s.Call(PhaseSetup)
				made := createAddressedDeployment(t, s, addressedDeploymentSpec{
					address: address, groupID: ingressGatewayGroupOfDomain(t, setup, address.Domain()), replicas: 1,
					revision: servingRevision{body: s.Name("it-delete"), healthPath: servingHealthPath},
				})
				c := s.Call(PhaseScenario)
				checked := deploymentTarget{c, protocol, made.id}
				if err := checked.terminate(t.Context()); err != nil {
					t.Fatal(err)
				}
				checked.awaitTerminated(t)
				checked.awaitPurged(t)

				if _, err := checked.read(t.Context()); !refusedAs(err, errcode.NotFound) {
					t.Errorf("read of the purged deployment: %v, want not found", err)
				}
				frontends := frontendAPI{c: c, protocol: protocol}
				if got, err := frontends.read(t.Context(), made.frontendID); !refusedAs(err, errcode.NotFound) {
					t.Errorf("read of the ingress frontend of the purged deployment = %+v, %v, want not found", got, err)
				}
				awaitAddressStatus(t, address, addressCall{subdomain: made.subdomain}, http.StatusNotFound)
			})
		})
	}
}

func (d deploymentTarget) terminate(ctx context.Context) error {
	if d.protocol == ProtocolGraphQL {
		return d.c.GraphQL(ctx, Operation{
			Field:     "terminateDeployment",
			Query:     `mutation($id: UUID!) { terminateDeployment(id: $id) { state } }`,
			Variables: map[string]any{"id": d.id},
		}, nil)
	}
	route := Route{Method: http.MethodPost, Path: "/v2/deployments/{deployment_id}/terminate", Args: []string{d.id}}
	return d.c.REST(ctx, route, map[string]any{}, nil)
}

func (d deploymentTarget) purge(ctx context.Context) error {
	if d.protocol == ProtocolGraphQL {
		return d.c.GraphQL(ctx, Operation{
			Field:     "purgeDeployment",
			Query:     `mutation($id: UUID!) { purgeDeployment(id: $id) { state } }`,
			Variables: map[string]any{"id": d.id},
		}, nil)
	}
	route := Route{Method: http.MethodPost, Path: "/v2/deployments/{deployment_id}/purge", Args: []string{d.id}}
	return d.c.REST(ctx, route, nil, nil)
}

func (d deploymentTarget) awaitTerminated(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), deploymentReadyTimeout)
	defer cancel()
	var last string
	err := Wait(ctx, func(ctx context.Context) (bool, error) {
		got, err := d.read(ctx)
		if err != nil {
			return false, err
		}
		last = strings.ToLower(got.state)
		return last == "terminated", nil
	})
	if err != nil {
		t.Fatalf("deployment %s is not terminated, state %q: %v", d.id, last, err)
	}
}

// awaitPurged purges the deployment. A purge is a conflict until the worker has closed the
// addresses, deleted the replica groups and recorded the usage of the replicas.
func (d deploymentTarget) awaitPurged(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), deploymentReadyTimeout)
	defer cancel()
	var last error
	err := Wait(ctx, func(ctx context.Context) (bool, error) {
		last = d.purge(ctx)
		if refusedAs(last, errcode.Conflict) {
			return false, nil
		}
		return true, last
	})
	if err != nil {
		t.Fatalf("purge the deployment %s: %v, last: %v", d.id, err, last)
	}
}
