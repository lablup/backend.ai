//go:build integration

package integration

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

const (
	deploymentReadyTimeout = 5 * time.Minute
	// deploymentRevisionEnv tells the revisions of a deployment apart.
	deploymentRevisionEnv = "IT_REVISION"
)

// deploymentTarget is a deployment as one phase calls it through one protocol.
type deploymentTarget struct {
	c        Caller
	protocol Protocol
	id       string
}

// deploymentView is what the scenarios read of a deployment through either protocol.
type deploymentView struct {
	state            string
	currentRevision  string
	targetRevisionID string
	targetGroupID    string
}

func TestDeploymentCreate(t *testing.T) {
	for _, protocol := range []Protocol{ProtocolGraphQL, ProtocolREST} {
		t.Run(string(protocol), func(t *testing.T) {
			RunScenario(t, "deployment.create", protocol, func(t *testing.T, s *Scenario) {
				id := createReadDeployment(t, s, protocol)
				got := deploymentTarget{s.Call(PhaseScenario), protocol, id}.waitReady(t, "")
				if got.currentRevision != got.targetRevisionID {
					t.Errorf("current revision = %s, want the target %s", got.currentRevision, got.targetRevisionID)
				}
			})
		})
	}
}

func TestDeploymentAddRevisionCustom(t *testing.T) {
	for _, protocol := range []Protocol{ProtocolGraphQL, ProtocolREST} {
		t.Run(string(protocol), func(t *testing.T) {
			RunScenario(t, "deployment.add-revision-custom", protocol, func(t *testing.T, s *Scenario) {
				setup := s.Call(PhaseSetup)
				image, err := setup.ImageID(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				id := createDeployment(t, s)
				before := deploymentTarget{setup, ProtocolREST, id}
				first := before.waitReady(t, "").currentRevision

				checked := deploymentTarget{s.Call(PhaseScenario), protocol, id}
				added := checked.addRevision(t, image)
				if added == first {
					t.Fatalf("added revision = %s, the one the deployment already runs", added)
				}
				checked.activate(t, added)
				checked.waitReady(t, added)
			})
		})
	}
}

func TestDeploymentRollback(t *testing.T) {
	for _, protocol := range []Protocol{ProtocolGraphQL, ProtocolREST} {
		t.Run(string(protocol), func(t *testing.T) {
			RunScenario(t, "deployment.rollback", protocol, func(t *testing.T, s *Scenario) {
				setup := s.Call(PhaseSetup)
				image, err := setup.ImageID(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				id := createDeployment(t, s)
				before := deploymentTarget{setup, ProtocolREST, id}
				first := before.waitReady(t, "").currentRevision
				second := before.addRevision(t, image)
				before.activate(t, second)
				before.waitReady(t, second)

				checked := deploymentTarget{s.Call(PhaseScenario), protocol, id}
				checked.activate(t, first)
				checked.waitReady(t, first)
			})
		})
	}
}

// createReadDeployment creates a deployment of one replica through the protocol of the scenario.
// The cleanup terminates and purges it.
func createReadDeployment(t *testing.T, s *Scenario, protocol Protocol) string {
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
	name := s.Name("it-deploy-create")
	var id string
	// Registered before the request: the server may create it and the response be lost.
	Cleanup(t, func(ctx context.Context) error {
		c := s.Call(PhaseCleanup)
		if id != "" {
			return removeDeployment(ctx, c, id)
		}
		ids, err := c.IDsByName(ctx, "/v2/deployments/search", name)
		for _, found := range ids {
			err = errors.Join(err, removeDeployment(ctx, c, found))
		}
		return err
	})
	c := s.Call(PhaseScenario)
	switch protocol {
	case ProtocolGraphQL:
		var created struct {
			EntityID string `json:"entityId"`
		}
		op := Operation{
			Field: "createDeployment",
			Query: `mutation($input: CreateDeploymentInput!) { createDeployment(input: $input) { entityId } }`,
			Variables: map[string]any{"input": map[string]any{
				"projectId": project, "resourceGroupId": group, "name": name, "replicaCount": 1,
				"initialRevision": deploymentRevisionInput(protocol, image, "1"),
			}},
		}
		if err := c.GraphQL(ctx, op, &created); err != nil {
			t.Fatal(err)
		}
		id = created.EntityID
	case ProtocolREST:
		var created struct {
			ID string `json:"id"`
		}
		in := map[string]any{
			"project_id": project, "resource_group_id": group, "name": name, "replica_count": 1,
			"initial_revision": deploymentRevisionInput(protocol, image, "1"),
		}
		if err := c.REST(ctx, Route{Method: http.MethodPost, Path: "/v2/deployments"}, in, &created); err != nil {
			t.Fatal(err)
		}
		id = created.ID
	}
	return id
}

// deploymentRevisionInput is a small revision of the image, marked in its environment.
func deploymentRevisionInput(protocol Protocol, image, marker string) map[string]any {
	imageKey, slotsKey, nameKey := "image_id", "resource_slots", "slot_name"
	if protocol == ProtocolGraphQL {
		imageKey, slotsKey, nameKey = "imageId", "resourceSlots", "slotName"
	}
	return map[string]any{
		imageKey: image,
		slotsKey: []map[string]string{
			{nameKey: "cpu", "quantity": "0.1"},
			{nameKey: "mem", "quantity": "67108864"},
		},
		"environ": map[string]string{deploymentRevisionEnv: marker},
	}
}

// addRevision adds a revision without activating it and returns its id.
func (d deploymentTarget) addRevision(t *testing.T, image string) string {
	t.Helper()
	return d.addRevisionOf(t, deploymentRevisionInput(d.protocol, image, "2"))
}

// addRevisionOf adds the revision of the input without activating it and returns its id.
func (d deploymentTarget) addRevisionOf(t *testing.T, input map[string]any) string {
	t.Helper()
	var revision string
	switch d.protocol {
	case ProtocolGraphQL:
		var added struct {
			FieldID string `json:"fieldId"`
		}
		op := Operation{
			Field:     "addDeploymentRevision",
			Query:     `mutation($id: UUID!, $input: AddDeploymentRevisionInput!) { addDeploymentRevision(deploymentId: $id, input: $input) { fieldId } }`,
			Variables: map[string]any{"id": d.id, "input": input},
		}
		if err := d.c.GraphQL(t.Context(), op, &added); err != nil {
			t.Fatal(err)
		}
		revision = added.FieldID
	case ProtocolREST:
		var added struct {
			ID string `json:"id"`
		}
		route := Route{Method: http.MethodPost, Path: "/v2/deployments/{deployment_id}/revisions", Args: []string{d.id}}
		if err := d.c.REST(t.Context(), route, input, &added); err != nil {
			t.Fatal(err)
		}
		revision = added.ID
	}
	if revision == "" {
		t.Fatal("the added revision has no id")
	}
	return revision
}

func (d deploymentTarget) activate(t *testing.T, revision string) {
	t.Helper()
	var err error
	switch d.protocol {
	case ProtocolGraphQL:
		err = d.c.GraphQL(t.Context(), Operation{
			Field:     "activateDeploymentRevision",
			Query:     `mutation($id: UUID!, $input: ActivateDeploymentRevisionInput!) { activateDeploymentRevision(id: $id, input: $input) { targetRevisionId } }`,
			Variables: map[string]any{"id": d.id, "input": map[string]any{"revisionId": revision}},
		}, nil)
	case ProtocolREST:
		route := Route{Method: http.MethodPost, Path: "/v2/deployments/{deployment_id}/activate-revision", Args: []string{d.id}}
		err = d.c.REST(t.Context(), route, map[string]any{"revision_id": revision}, nil)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func (d deploymentTarget) read(ctx context.Context) (deploymentView, error) {
	if d.protocol == ProtocolGraphQL {
		var got struct {
			State            string `json:"state"`
			CurrentRevision  string `json:"currentRevisionId"`
			TargetRevisionID string `json:"targetRevisionId"`
			TargetGroupID    string `json:"targetReplicaGroupId"`
		}
		err := d.c.GraphQL(ctx, Operation{
			Field:     "deployment",
			Query:     `query($id: UUID!) { deployment(id: $id) { state currentRevisionId targetRevisionId targetReplicaGroupId } }`,
			Variables: map[string]any{"id": d.id},
		}, &got)
		return deploymentView{state: strings.ToLower(got.State), currentRevision: got.CurrentRevision, targetRevisionID: got.TargetRevisionID, targetGroupID: got.TargetGroupID}, err
	}
	var got struct {
		State            string `json:"state"`
		CurrentRevision  string `json:"current_revision_id"`
		TargetRevisionID string `json:"target_revision_id"`
		TargetGroupID    string `json:"target_replica_group_id"`
	}
	err := d.c.REST(ctx, Route{Method: http.MethodGet, Path: "/v2/deployments/{deployment_id}", Args: []string{d.id}}, nil, &got)
	return deploymentView{state: strings.ToLower(got.State), currentRevision: got.CurrentRevision, targetRevisionID: got.TargetRevisionID, targetGroupID: got.TargetGroupID}, err
}

// waitReady reads the deployment until it is ready and its current revision is the one
// given, any revision when empty.
func (d deploymentTarget) waitReady(t *testing.T, revision string) deploymentView {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), deploymentReadyTimeout)
	defer cancel()
	var last deploymentView
	err := Wait(ctx, func(ctx context.Context) (bool, error) {
		got, err := d.read(ctx)
		if err != nil {
			return false, err
		}
		last = got
		current := got.currentRevision != "" && (revision == "" || got.currentRevision == revision)
		return got.state == "ready" && current, nil
	})
	if err != nil {
		t.Fatal(fmt.Errorf("deployment %s is not ready with revision %q: state %q, current %q, target %q: %w",
			d.id, revision, last.state, last.currentRevision, last.targetRevisionID, err))
	}
	return last
}
