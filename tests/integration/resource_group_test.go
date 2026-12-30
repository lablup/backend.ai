//go:build integration

package integration

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
)

const resourceGroupSelection = `id: entityId name description is_active: isActive is_public: isPublic ` +
	`is_default: isDefault allowed_session_types: allowedSessionTypes`

// scenarioResourceGroup is a resource group as both protocols answer it. The values of the enums
// are in lower case.
type scenarioResourceGroup struct {
	ID                  string   `json:"id"`
	Name                string   `json:"name"`
	Description         string   `json:"description"`
	IsActive            bool     `json:"is_active"`
	IsPublic            bool     `json:"is_public"`
	IsDefault           bool     `json:"is_default"`
	AllowedSessionTypes []string `json:"allowed_session_types"`
}

// resourceGroupValues is the values of a resource group that a scenario sets. An update keeps the
// name.
type resourceGroupValues struct {
	name         string
	description  string
	isActive     bool
	sessionTypes []string
}

// resourceGroupAPI makes the resource group calls of one phase with one protocol.
type resourceGroupAPI struct {
	c        Caller
	protocol Protocol
}

func newResourceGroupAPI(s *Scenario, phase Phase, protocol Protocol) resourceGroupAPI {
	return resourceGroupAPI{c: s.Call(phase), protocol: protocol}
}

func TestResourceGroupCreate(t *testing.T) {
	runResourceGroupScenario(t, "resource-group.create", func(t *testing.T, s *Scenario, protocol Protocol) {
		api := newResourceGroupAPI(s, PhaseScenario, protocol)
		values := newResourceGroupValues(s)
		// The server makes a resource group active by default.
		values.isActive = false
		id := createScenarioResourceGroup(t, s, api, values)
		assertListedResourceGroup(t, api, values.name, scenarioResourceGroup{
			ID: id, Name: values.name, Description: values.description, IsActive: values.isActive,
			AllowedSessionTypes: values.sessionTypes,
		})
	})
}

func TestResourceGroupEdit(t *testing.T) {
	runResourceGroupScenario(t, "resource-group.edit", func(t *testing.T, s *Scenario, protocol Protocol) {
		id, name := createReadyResourceGroup(t, s)
		api := newResourceGroupAPI(s, PhaseScenario, protocol)
		values := resourceGroupValues{description: "Edited " + name, isActive: false, sessionTypes: []string{"batch", "inference"}}
		if err := api.update(t.Context(), id, values); err != nil {
			t.Fatal(err)
		}
		assertListedResourceGroup(t, api, name, scenarioResourceGroup{
			ID: id, Name: name, Description: values.description, IsActive: values.isActive,
			AllowedSessionTypes: values.sessionTypes,
		})
	})
}

func TestResourceGroupDelete(t *testing.T) {
	runResourceGroupScenario(t, "resource-group.delete", func(t *testing.T, s *Scenario, protocol Protocol) {
		id, name := createReadyResourceGroup(t, s)
		api := newResourceGroupAPI(s, PhaseScenario, protocol)
		// The list shows the resource group, so that its absence later tells of the deletion.
		if got := listResourceGroups(t, api, name); len(got) != 1 {
			t.Fatalf("resource groups before the deletion = %+v, want one", got)
		}
		if err := api.purge(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		if got := listResourceGroups(t, api, name); len(got) != 0 {
			t.Errorf("resource groups after the deletion = %+v, want none", got)
		}
	})
}

func runResourceGroupScenario(t *testing.T, name string, body func(*testing.T, *Scenario, Protocol)) {
	t.Helper()
	for _, protocol := range []Protocol{ProtocolGraphQL, ProtocolREST} {
		t.Run(string(protocol), func(t *testing.T) {
			RunScenario(t, name, protocol, func(t *testing.T, s *Scenario) {
				body(t, s, protocol)
			})
		})
	}
}

// createScenarioResourceGroup creates a resource group that the cleanup purges. It is neither
// public nor the default one, so that no session of another run lands on it.
func createScenarioResourceGroup(t *testing.T, s *Scenario, api resourceGroupAPI, values resourceGroupValues) string {
	t.Helper()
	// Registered before the request: the server may create it and the response be lost.
	Cleanup(t, func(ctx context.Context) error {
		return newResourceGroupAPI(s, PhaseCleanup, ProtocolREST).remove(ctx, values.name)
	})
	id, err := api.create(t.Context(), values)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// createReadyResourceGroup prepares a resource group and returns its id and name.
func createReadyResourceGroup(t *testing.T, s *Scenario) (string, string) {
	t.Helper()
	values := newResourceGroupValues(s)
	return createScenarioResourceGroup(t, s, newResourceGroupAPI(s, PhaseSetup, ProtocolREST), values), values.name
}

func newResourceGroupValues(s *Scenario) resourceGroupValues {
	name := s.Name("it-rg")
	return resourceGroupValues{name: name, description: "API scenario " + name, isActive: true, sessionTypes: []string{"interactive"}}
}

func listResourceGroups(t *testing.T, api resourceGroupAPI, name string) []scenarioResourceGroup {
	t.Helper()
	got, err := api.list(t.Context(), name)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// assertListedResourceGroup checks that the list holds the one resource group of the name with the
// wanted values.
func assertListedResourceGroup(t *testing.T, api resourceGroupAPI, name string, want scenarioResourceGroup) {
	t.Helper()
	got := listResourceGroups(t, api, name)
	if len(got) != 1 || !equalResourceGroups(got[0], want) {
		t.Errorf("resource groups = %+v, want %+v", got, want)
	}
}

func equalResourceGroups(a, b scenarioResourceGroup) bool {
	return a.ID == b.ID && a.Name == b.Name && a.Description == b.Description && a.IsActive == b.IsActive &&
		a.IsPublic == b.IsPublic && a.IsDefault == b.IsDefault &&
		slices.Equal(a.AllowedSessionTypes, b.AllowedSessionTypes)
}

func resourceGroupRoute(method, id, suffix string) Route {
	return Route{Method: method, Path: "/v2/resource-groups/{resource_group_id}" + suffix, Args: []string{id}}
}

// resourceGroupGraphQLSessionTypes returns the session types as GraphQL writes them.
func resourceGroupGraphQLSessionTypes(types []string) []string {
	var upper []string
	for _, sessionType := range types {
		upper = append(upper, strings.ToUpper(sessionType))
	}
	return upper
}

func (a resourceGroupAPI) create(ctx context.Context, values resourceGroupValues) (string, error) {
	var created scenarioResourceGroup
	if a.protocol == ProtocolREST {
		body := map[string]any{
			"name": values.name, "description": values.description, "is_active": values.isActive,
			"is_public": false, "is_default": false, "allowed_session_types": values.sessionTypes,
		}
		err := a.c.REST(ctx, Route{Method: http.MethodPost, Path: "/v2/resource-groups"}, body, &created)
		return created.ID, err
	}
	body := map[string]any{
		"name": values.name, "description": values.description, "isActive": values.isActive,
		"isPublic": false, "isDefault": false,
		"allowedSessionTypes": resourceGroupGraphQLSessionTypes(values.sessionTypes),
	}
	err := a.c.GraphQL(ctx, Operation{
		Field:     "adminCreateResourceGroup",
		Query:     `mutation($input: CreateResourceGroupInput!) { adminCreateResourceGroup(input: $input) { id: entityId } }`,
		Variables: map[string]any{"input": body},
	}, &created)
	return created.ID, err
}

func (a resourceGroupAPI) update(ctx context.Context, id string, values resourceGroupValues) error {
	if a.protocol == ProtocolREST {
		body := map[string]any{
			"description": values.description, "is_active": values.isActive, "allowed_session_types": values.sessionTypes,
		}
		return a.c.REST(ctx, resourceGroupRoute(http.MethodPatch, id, ""), body, nil)
	}
	body := map[string]any{
		"description": values.description, "isActive": values.isActive,
		"allowedSessionTypes": resourceGroupGraphQLSessionTypes(values.sessionTypes),
	}
	return a.c.GraphQL(ctx, Operation{
		Field:     "updateResourceGroup",
		Query:     `mutation($id: UUID!, $input: UpdateResourceGroupInput!) { updateResourceGroup(id: $id, input: $input) { entityId } }`,
		Variables: map[string]any{"id": id, "input": body},
	}, nil)
}

// purge deletes the resource group for good; the server has no soft delete of one.
func (a resourceGroupAPI) purge(ctx context.Context, id string) error {
	if a.protocol == ProtocolREST {
		return a.c.REST(ctx, resourceGroupRoute(http.MethodPost, id, "/purge"), nil, nil)
	}
	return a.c.GraphQL(ctx, Operation{
		Field:     "purgeResourceGroup",
		Query:     `mutation($id: UUID!) { purgeResourceGroup(id: $id) { entityId } }`,
		Variables: map[string]any{"id": id},
	}, nil)
}

// list returns the resource groups of the name.
func (a resourceGroupAPI) list(ctx context.Context, name string) ([]scenarioResourceGroup, error) {
	filter := map[string]any{"name": map[string]any{"equals": name}}
	var page struct {
		Items []scenarioResourceGroup `json:"items"`
	}
	if a.protocol == ProtocolREST {
		err := a.c.REST(ctx, Route{Method: http.MethodPost, Path: "/v2/resource-groups/search"}, map[string]any{"filter": filter}, &page)
		return page.Items, err
	}
	err := a.c.GraphQL(ctx, Operation{
		Field:     "adminResourceGroups",
		Query:     `query($filter: AdminResourceGroupFilter) { adminResourceGroups(filter: $filter) { items { ` + resourceGroupSelection + ` } } }`,
		Variables: map[string]any{"filter": filter},
	}, &page)
	for i := range page.Items {
		types := page.Items[i].AllowedSessionTypes
		for j := range types {
			types[j] = strings.ToLower(types[j])
		}
	}
	return page.Items, err
}

// remove purges the resource groups of the name, if any.
func (a resourceGroupAPI) remove(ctx context.Context, name string) error {
	found, err := a.list(ctx, name)
	if err != nil {
		return err
	}
	for _, g := range found {
		err = errors.Join(err, a.purge(ctx, g.ID))
	}
	return err
}
