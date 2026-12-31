//go:build integration

// The deployment preset scenarios. A preset belongs to a runtime variant, so each makes one of its
// own; the preset values and the model definition are not used.

package integration

import (
	"context"
	"errors"
	"math/big"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

// deploymentPresetValues are the values of a preset the scenarios set and read back. Slots maps a
// slot name to its quantity.
type deploymentPresetValues struct {
	Name           string
	Description    string
	ImageID        string
	ClusterMode    string
	ClusterSize    int
	StartupCommand string
	ResourceOpts   map[string]string
	Environ        map[string]string
	Slots          map[string]string
	ReplicaCount   int
	// NoAddress is an empty list of ingress frontends; false is not specified, null.
	NoAddress            bool
	RevisionHistoryLimit int
}

type deploymentPresetREST struct {
	ID             string            `json:"id"`
	Name           string            `json:"name"`
	Description    string            `json:"description"`
	ImageID        string            `json:"image_id"`
	ClusterMode    string            `json:"cluster_mode"`
	ClusterSize    int               `json:"cluster_size"`
	StartupCommand string            `json:"startup_command"`
	ResourceOpts   map[string]string `json:"resource_opts"`
	Environ        map[string]string `json:"environ"`
	ResourceSlots  []struct {
		SlotName string `json:"slot_name"`
		Quantity string `json:"quantity"`
	} `json:"resource_slots"`
	Defaults struct {
		ReplicaCount         int         `json:"replica_count"`
		IngressFrontends     *[]struct{} `json:"ingress_frontends"`
		RevisionHistoryLimit int         `json:"revision_history_limit"`
	} `json:"deployment_defaults"`
}

type deploymentPresetGraphQL struct {
	ID             string            `json:"entityId"`
	Name           string            `json:"name"`
	Description    string            `json:"description"`
	ImageID        string            `json:"imageId"`
	ClusterMode    string            `json:"clusterMode"`
	ClusterSize    int               `json:"clusterSize"`
	StartupCommand string            `json:"startupCommand"`
	ResourceOpts   map[string]string `json:"resourceOpts"`
	Environ        map[string]string `json:"environ"`
	ResourceSlots  []struct {
		SlotName string `json:"slotName"`
		Quantity string `json:"quantity"`
	} `json:"resourceSlots"`
	Defaults struct {
		ReplicaCount         int         `json:"replicaCount"`
		IngressFrontends     *[]struct{} `json:"ingressFrontends"`
		RevisionHistoryLimit int         `json:"revisionHistoryLimit"`
	} `json:"deploymentDefaults"`
}

const deploymentPresetFields = `entityId name description imageId clusterMode clusterSize startupCommand resourceOpts environ
	resourceSlots { slotName quantity } deploymentDefaults { replicaCount ingressFrontends { targetPort ingressGatewayGroupId } revisionHistoryLimit }`

// deploymentPreset is a preset that exists and the values it is to have.
type deploymentPreset struct {
	ID     string
	Values deploymentPresetValues
}

// deploymentPresetTarget is the preset a scenario makes and what it is made of.
type deploymentPresetTarget struct {
	RuntimeVariantID string
	Values           deploymentPresetValues
}

func TestDeploymentPresetCreate(t *testing.T) {
	for _, protocol := range []Protocol{ProtocolGraphQL, ProtocolREST} {
		t.Run(string(protocol), func(t *testing.T) {
			RunScenario(t, "deployment-preset.create", protocol, func(t *testing.T, s *Scenario) {
				target := newDeploymentPresetTarget(t, s)
				c := s.Call(PhaseScenario)
				id := createDeploymentPreset(t, c, protocol, target)
				checkDeploymentPreset(t, readDeploymentPreset(t, c, protocol, id), target.Values)
			})
		})
	}
}

func TestDeploymentPresetEdit(t *testing.T) {
	for _, protocol := range []Protocol{ProtocolGraphQL, ProtocolREST} {
		t.Run(string(protocol), func(t *testing.T) {
			RunScenario(t, "deployment-preset.edit", protocol, func(t *testing.T, s *Scenario) {
				target := newDeploymentPresetTarget(t, s)
				id := createDeploymentPreset(t, s.Call(PhaseSetup), ProtocolREST, target)
				want := target.Values
				want.Name += "-edited"
				want.Description = "edited description"
				want.ClusterSize = 3
				want.StartupCommand = "sleep 7200"
				want.ResourceOpts = map[string]string{"shmem": "256m"}
				want.Environ = map[string]string{"IT_EDITED": "yes"}
				want.Slots = map[string]string{"cpu": "0.3", "mem": "134217728"}
				want.ReplicaCount = 4
				want.NoAddress = false
				want.RevisionHistoryLimit = 7
				c := s.Call(PhaseScenario)
				editDeploymentPreset(t, c, protocol, deploymentPreset{ID: id, Values: want})
				checkDeploymentPreset(t, readDeploymentPreset(t, c, protocol, id), want)
			})
		})
	}
}

func TestDeploymentPresetDelete(t *testing.T) {
	for _, protocol := range []Protocol{ProtocolGraphQL, ProtocolREST} {
		t.Run(string(protocol), func(t *testing.T) {
			RunScenario(t, "deployment-preset.delete", protocol, func(t *testing.T, s *Scenario) {
				target := newDeploymentPresetTarget(t, s)
				id := createDeploymentPreset(t, s.Call(PhaseSetup), ProtocolREST, target)
				c := s.Call(PhaseScenario)
				name := target.Values.Name
				if got := listDeploymentPresets(t, c, protocol, name); len(got) != 1 || got[0] != id {
					t.Fatalf("presets named %s = %v, want [%s]", name, got, id)
				}
				deleteDeploymentPreset(t, c, protocol, id)
				if got := listDeploymentPresets(t, c, protocol, name); len(got) != 0 {
					t.Errorf("presets named %s = %v after the deletion, want none", name, got)
				}
			})
		})
	}
}

// newDeploymentPresetTarget creates a runtime variant, which the cleanup purges, and chooses the
// values of a preset of it: none is the default of the server.
func newDeploymentPresetTarget(t *testing.T, s *Scenario) deploymentPresetTarget {
	t.Helper()
	image, err := s.Call(PhaseSetup).ImageID(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return deploymentPresetTarget{
		RuntimeVariantID: createDeploymentPresetVariant(t, s),
		Values: deploymentPresetValues{
			Name: s.Name("it-deployment-preset"), Description: "created description", ImageID: image,
			ClusterMode: "MULTI_NODE", ClusterSize: 2, StartupCommand: "sleep 3600",
			ResourceOpts: map[string]string{"shmem": "128m"},
			Environ:      map[string]string{"IT_CREATED": "yes"},
			Slots:        map[string]string{"cpu": "0.2", "mem": "67108864"},
			ReplicaCount: 3, NoAddress: true, RevisionHistoryLimit: 5,
		},
	}
}

func createDeploymentPresetVariant(t *testing.T, s *Scenario) string {
	t.Helper()
	name := s.Name("it-deployment-preset")
	at := func(id string) Route {
		return Route{Method: http.MethodPost, Path: "/v2/runtime-variants/{runtime_variant_id}/purge", Args: []string{id}}
	}
	var created struct {
		ID string `json:"id"`
	}
	// Registered before the request: the server may create it and the response be lost.
	Cleanup(t, func(ctx context.Context) error {
		c := s.Call(PhaseCleanup)
		if created.ID != "" {
			return c.REST(ctx, at(created.ID), nil, nil)
		}
		ids, err := c.IDsByName(ctx, "/v2/runtime-variants/search", name)
		for _, id := range ids {
			err = errors.Join(err, c.REST(ctx, at(id), nil, nil))
		}
		return err
	})
	route := Route{Method: http.MethodPost, Path: "/v2/runtime-variants"}
	if err := s.Call(PhaseSetup).REST(t.Context(), route, map[string]any{"name": name}, &created); err != nil {
		t.Fatal(err)
	}
	return created.ID
}

func deploymentPresetRoute(method, suffix, id string) Route {
	return Route{Method: method, Path: "/v2/deployment-revision-presets/{deployment_revision_preset_id}" + suffix, Args: []string{id}}
}

// createDeploymentPreset creates the preset that the cleanup purges unless it is gone.
func createDeploymentPreset(t *testing.T, c Caller, protocol Protocol, target deploymentPresetTarget) string {
	t.Helper()
	ctx, s, v := t.Context(), c.s, target.Values
	var id string
	// Registered before the request: the server may create it and the response be lost.
	Cleanup(t, func(ctx context.Context) error {
		c := s.Call(PhaseCleanup)
		if id != "" {
			return removeDeploymentPreset(ctx, c, id)
		}
		ids, err := c.IDsByName(ctx, "/v2/deployment-revision-presets/search", v.Name)
		for _, found := range ids {
			err = errors.Join(err, removeDeploymentPreset(ctx, c, found))
		}
		return err
	})
	if protocol == ProtocolGraphQL {
		in := v.graphQLInput()
		in["runtimeVariantId"] = target.RuntimeVariantID
		create := Operation{
			Field:     "adminCreateDeploymentRevisionPreset",
			Query:     `mutation($input: CreateDeploymentRevisionPresetInput!) { adminCreateDeploymentRevisionPreset(input: $input) { entityId } }`,
			Variables: map[string]any{"input": in},
		}
		var created deploymentPresetGraphQL
		if err := c.GraphQL(ctx, create, &created); err != nil {
			t.Fatal(err)
		}
		id = created.ID
		return id
	}
	in := v.restInput()
	in["runtime_variant_id"] = target.RuntimeVariantID
	var created deploymentPresetREST
	if err := c.REST(ctx, Route{Method: http.MethodPost, Path: "/v2/deployment-revision-presets"}, in, &created); err != nil {
		t.Fatal(err)
	}
	id = created.ID
	return id
}

// frontends is the list sent: an empty one or null.
func (v deploymentPresetValues) frontends() []map[string]any {
	if v.NoAddress {
		return []map[string]any{}
	}
	return nil
}

func (v deploymentPresetValues) graphQLInput() map[string]any {
	var slots []map[string]string
	for name, quantity := range v.Slots {
		slots = append(slots, map[string]string{"slotName": name, "quantity": quantity})
	}
	return map[string]any{
		"name": v.Name, "description": v.Description, "imageId": v.ImageID,
		"clusterMode": v.ClusterMode, "clusterSize": v.ClusterSize, "startupCommand": v.StartupCommand,
		"resourceOpts": v.ResourceOpts, "environ": v.Environ, "resourceSlots": slots,
		"deploymentDefaults": map[string]any{
			"replicaCount": v.ReplicaCount, "ingressFrontends": v.frontends(), "revisionHistoryLimit": v.RevisionHistoryLimit,
		},
	}
}

func (v deploymentPresetValues) restInput() map[string]any {
	var slots []map[string]string
	for name, quantity := range v.Slots {
		slots = append(slots, map[string]string{"slot_name": name, "quantity": quantity})
	}
	return map[string]any{
		"name": v.Name, "description": v.Description, "image_id": v.ImageID,
		"cluster_mode": strings.ToLower(v.ClusterMode), "cluster_size": v.ClusterSize, "startup_command": v.StartupCommand,
		"resource_opts": v.ResourceOpts, "environ": v.Environ, "resource_slots": slots,
		"deployment_defaults": map[string]any{
			"replica_count": v.ReplicaCount, "ingress_frontends": v.frontends(), "revision_history_limit": v.RevisionHistoryLimit,
		},
	}
}

func editDeploymentPreset(t *testing.T, c Caller, protocol Protocol, to deploymentPreset) {
	t.Helper()
	var err error
	if protocol == ProtocolGraphQL {
		err = c.GraphQL(t.Context(), Operation{
			Field:     "updateDeploymentRevisionPreset",
			Query:     `mutation($id: UUID!, $input: UpdateDeploymentRevisionPresetInput!) { updateDeploymentRevisionPreset(id: $id, input: $input) { entityId } }`,
			Variables: map[string]any{"id": to.ID, "input": to.Values.graphQLInput()},
		}, nil)
	} else {
		err = c.REST(t.Context(), deploymentPresetRoute(http.MethodPatch, "", to.ID), to.Values.restInput(), nil)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func readDeploymentPreset(t *testing.T, c Caller, protocol Protocol, id string) deploymentPresetValues {
	t.Helper()
	var got deploymentPresetREST
	if protocol == ProtocolGraphQL {
		read := Operation{
			Field:     "deploymentRevisionPreset",
			Query:     `query($id: UUID!) { deploymentRevisionPreset(id: $id) { ` + deploymentPresetFields + ` } }`,
			Variables: map[string]any{"id": id},
		}
		var node deploymentPresetGraphQL
		if err := c.GraphQL(t.Context(), read, &node); err != nil {
			t.Fatal(err)
		}
		got = deploymentPresetREST(node)
	} else if err := c.REST(t.Context(), deploymentPresetRoute(http.MethodGet, "", id), nil, &got); err != nil {
		t.Fatal(err)
	}
	slots := map[string]string{}
	for _, slot := range got.ResourceSlots {
		slots[slot.SlotName] = slot.Quantity
	}
	return deploymentPresetValues{
		Name: got.Name, Description: got.Description, ImageID: got.ImageID,
		ClusterMode: strings.ToUpper(got.ClusterMode), ClusterSize: got.ClusterSize, StartupCommand: got.StartupCommand,
		ResourceOpts: got.ResourceOpts, Environ: got.Environ, Slots: slots,
		ReplicaCount: got.Defaults.ReplicaCount, NoAddress: got.Defaults.IngressFrontends != nil,
		RevisionHistoryLimit: got.Defaults.RevisionHistoryLimit,
	}
}

// checkDeploymentPreset compares the values read back with those wanted. The quantities are
// compared as numbers: the server may write one in another form.
func checkDeploymentPreset(t *testing.T, got, want deploymentPresetValues) {
	t.Helper()
	got.Slots, want.Slots = deploymentPresetQuantities(got.Slots), deploymentPresetQuantities(want.Slots)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("deployment preset = %+v, want %+v", got, want)
	}
}

func deploymentPresetQuantities(slots map[string]string) map[string]string {
	out := map[string]string{}
	for name, quantity := range slots {
		if value, ok := new(big.Rat).SetString(quantity); ok {
			quantity = value.RatString()
		}
		out[name] = quantity
	}
	return out
}

// listDeploymentPresets returns the ids of the presets of the list that have the name.
func listDeploymentPresets(t *testing.T, c Caller, protocol Protocol, name string) []string {
	t.Helper()
	if protocol == ProtocolREST {
		ids, err := c.IDsByName(t.Context(), "/v2/deployment-revision-presets/search", name)
		if err != nil {
			t.Fatal(err)
		}
		return ids
	}
	list := Operation{
		Field:     "adminDeploymentRevisionPresets",
		Query:     `query($filter: AdminDeploymentRevisionPresetFilter) { adminDeploymentRevisionPresets(filter: $filter) { items { entityId } } }`,
		Variables: map[string]any{"filter": map[string]any{"name": map[string]any{"equals": name}}},
	}
	var page struct {
		Items []deploymentPresetGraphQL `json:"items"`
	}
	if err := c.GraphQL(t.Context(), list, &page); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, item := range page.Items {
		ids = append(ids, item.ID)
	}
	return ids
}

func deleteDeploymentPreset(t *testing.T, c Caller, protocol Protocol, id string) {
	t.Helper()
	var err error
	if protocol == ProtocolGraphQL {
		err = c.GraphQL(t.Context(), Operation{
			Field:     "purgeDeploymentRevisionPreset",
			Query:     `mutation($id: UUID!) { purgeDeploymentRevisionPreset(id: $id) { entityId } }`,
			Variables: map[string]any{"id": id},
		}, nil)
	} else {
		err = c.REST(t.Context(), deploymentPresetRoute(http.MethodPost, "/purge", id), nil, nil)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// removeDeploymentPreset purges the preset; one that is already gone is left.
func removeDeploymentPreset(ctx context.Context, c Caller, id string) error {
	err := c.REST(ctx, deploymentPresetRoute(http.MethodPost, "/purge", id), nil, nil)
	if call, ok := errors.AsType[*CallError](err); ok && call.Status == http.StatusNotFound {
		return nil
	}
	return err
}
