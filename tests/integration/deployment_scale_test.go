//go:build integration

package integration

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/errcode"
)

type scaledDeployment struct {
	ID           string `json:"id"`
	State        string `json:"state"`
	ReplicaCount int    `json:"replica_count"`
}

func TestDeploymentScale(t *testing.T) {
	const want = 2
	for _, protocol := range []Protocol{ProtocolGraphQL, ProtocolREST} {
		t.Run(string(protocol), func(t *testing.T) {
			RunScenario(t, "deployment.scale", protocol, func(t *testing.T, s *Scenario) {
				id := createDeployment(t, s)
				var got int
				switch protocol {
				case ProtocolGraphQL:
					got = scaleByGraphQL(t, s.Call(PhaseScenario), id, want)
				case ProtocolREST:
					got = scaleByREST(t, s.Call(PhaseScenario), id, want)
				}
				if got != want {
					t.Errorf("replica count = %d, want %d", got, want)
				}
			})
		})
	}
}

// createDeployment creates a deployment of one replica that the cleanup terminates and purges.
func createDeployment(t *testing.T, s *Scenario) string {
	t.Helper()
	ctx, setup := t.Context(), s.Call(PhaseSetup)
	project, err := setup.ProjectID(ctx)
	if err != nil {
		t.Fatal(err)
	}
	group, err := setup.ResourceGroupID(ctx)
	if err != nil {
		t.Fatal(err)
	}
	image, err := setup.ImageID(ctx)
	if err != nil {
		t.Fatal(err)
	}
	name := s.Name("it-scale")
	var created scaledDeployment
	// Registered before the request: the server may create it and the response be lost.
	Cleanup(t, func(ctx context.Context) error {
		c := s.Call(PhaseCleanup)
		if created.ID != "" {
			return removeDeployment(ctx, c, created.ID)
		}
		ids, err := c.IDsByName(ctx, "/v2/deployments/search", name)
		for _, id := range ids {
			err = errors.Join(err, removeDeployment(ctx, c, id))
		}
		return err
	})
	in := map[string]any{
		"project_id": project, "resource_group_id": group, "name": name, "replica_count": 1,
		"initial_revision": map[string]any{
			"image_id": image,
			"resource_slots": []map[string]string{
				{"slot_name": "cpu", "quantity": "0.1"},
				{"slot_name": "mem", "quantity": "67108864"},
			},
		},
	}
	if err := setup.REST(ctx, Route{Method: http.MethodPost, Path: "/v2/deployments"}, in, &created); err != nil {
		t.Fatal(err)
	}
	return created.ID
}

// removeDeployment terminates and purges the deployment. One that is already purged is removed.
func removeDeployment(ctx context.Context, c Caller, id string) error {
	at := func(method, suffix string) Route {
		return Route{Method: method, Path: "/v2/deployments/{deployment_id}" + suffix, Args: []string{id}}
	}
	if err := c.REST(ctx, at(http.MethodPost, "/terminate"), map[string]any{}, nil); err != nil {
		if refusedAs(err, errcode.NotFound) {
			return nil
		}
		return err
	}
	err := Wait(ctx, func(ctx context.Context) (bool, error) {
		var d scaledDeployment
		err := c.REST(ctx, at(http.MethodGet, ""), nil, &d)
		return d.State == "terminated", err
	})
	if err != nil {
		return err
	}
	// A purge is a conflict until the worker has closed the addresses, deleted the replica
	// groups from the environment and recorded the usage of the replicas.
	var last error
	err = Wait(ctx, func(ctx context.Context) (bool, error) {
		last = c.REST(ctx, at(http.MethodPost, "/purge"), nil, nil)
		if callErr, ok := errors.AsType[*CallError](last); ok && callErr.Status == http.StatusConflict {
			return false, nil
		}
		return true, last
	})
	if err != nil {
		return errors.Join(err, last)
	}
	return nil
}

// refusedAs reports whether the server refused the call with an error code of the kind, in
// either protocol.
func refusedAs(err error, kind errcode.Kind) bool {
	callErr, ok := errors.AsType[*CallError](err)
	return ok && slices.ContainsFunc(callErr.Codes, func(code string) bool {
		return strings.HasSuffix(code, "_"+string(kind))
	})
}

// scaleByGraphQL changes the replica count and returns the one read back.
func scaleByGraphQL(t *testing.T, c Caller, id string, replicas int) int {
	t.Helper()
	update := Operation{
		Field:     "updateDeployment",
		Query:     `mutation($id: UUID!, $input: UpdateDeploymentInput!) { updateDeployment(id: $id, input: $input) { replicaCount } }`,
		Variables: map[string]any{"id": id, "input": map[string]any{"replicaCount": replicas}},
	}
	if err := c.GraphQL(t.Context(), update, nil); err != nil {
		t.Fatal(err)
	}
	read := Operation{
		Field:     "deployment",
		Query:     `query($id: UUID!) { deployment(id: $id) { replicaCount } }`,
		Variables: map[string]any{"id": id},
	}
	var got struct {
		ReplicaCount int `json:"replicaCount"`
	}
	if err := c.GraphQL(t.Context(), read, &got); err != nil {
		t.Fatal(err)
	}
	return got.ReplicaCount
}

// scaleByREST changes the replica count and returns the one read back.
func scaleByREST(t *testing.T, c Caller, id string, replicas int) int {
	t.Helper()
	route := Route{Method: http.MethodPatch, Path: "/v2/deployments/{deployment_id}", Args: []string{id}}
	if err := c.REST(t.Context(), route, map[string]any{"replica_count": replicas}, nil); err != nil {
		t.Fatal(err)
	}
	route.Method = http.MethodGet
	var got scaledDeployment
	if err := c.REST(t.Context(), route, nil, &got); err != nil {
		t.Fatal(err)
	}
	return got.ReplicaCount
}
