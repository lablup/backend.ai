//go:build integration

package integration

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	projectStateTimeout = 2 * time.Minute

	projectReady   = "ready"
	projectDeleted = "deleted"
	projectPurging = "purging"

	projectPurgeRequested = "purged"

	projectSelection = `id: entityId name description integration_name: integrationName domain_id: domainId ` +
		`state desired_state: desiredState`
)

// scenarioProject is a project as both protocols answer it. The values of the enums are in lower case.
type scenarioProject struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Description     string `json:"description"`
	IntegrationName string `json:"integration_name"`
	DomainID        string `json:"domain_id"`
	State           string `json:"state"`
	DesiredState    string `json:"desired_state"`
}

func (p scenarioProject) projectLowerEnums() scenarioProject {
	p.State = strings.ToLower(p.State)
	p.DesiredState = strings.ToLower(p.DesiredState)
	return p
}

// projectValues is the values of a project that a scenario sets. An update keeps the domain.
type projectValues struct {
	domainID        string
	name            string
	description     string
	integrationName string
}

// projectAPI makes the project calls of one phase with one protocol.
type projectAPI struct {
	c        Caller
	protocol Protocol
}

func newProjectAPI(s *Scenario, phase Phase, protocol Protocol) projectAPI {
	return projectAPI{c: s.Call(phase), protocol: protocol}
}

func TestProjectCreate(t *testing.T) {
	runProjectScenario(t, "project.create", func(t *testing.T, s *Scenario, protocol Protocol) {
		api := newProjectAPI(s, PhaseScenario, protocol)
		values := newProjectValues(s, projectCallerDomain(t, s))
		id := createScenarioProject(t, s, api, values)
		want := scenarioProject{
			ID: id, Name: values.name, Description: values.description, IntegrationName: values.integrationName,
			DomainID: values.domainID, State: projectReady,
		}
		if got := readProject(t, api, id); got != want {
			t.Errorf("project = %+v, want %+v", got, want)
		}
	})
}

func TestProjectEdit(t *testing.T) {
	runProjectScenario(t, "project.edit", func(t *testing.T, s *Scenario, protocol Protocol) {
		id := createReadyProject(t, s, projectCallerDomain(t, s))
		api, values := newProjectAPI(s, PhaseScenario, protocol), newProjectValues(s, "")
		if err := api.update(t.Context(), id, values); err != nil {
			t.Fatal(err)
		}
		got := readProject(t, api, id)
		if got.Name != values.name || got.Description != values.description || got.IntegrationName != values.integrationName {
			t.Errorf("project = %+v, want the values %+v", got, values)
		}
	})
}

func TestProjectEditMembers(t *testing.T) {
	runProjectScenario(t, "project.edit-members", func(t *testing.T, s *Scenario, protocol Protocol) {
		domainID := projectCallerDomain(t, s)
		// The user is created first, so that the cleanup removes the project before it.
		userID := createProjectMemberUser(t, s, domainID)
		id := createReadyProject(t, s, domainID)
		api := newProjectAPI(s, PhaseScenario, protocol)
		before := readProjectMembers(t, api, id)
		if slices.Contains(before, userID) {
			t.Fatalf("members before the join = %q, with the user", before)
		}
		want := append(slices.Clone(before), userID)
		slices.Sort(want)

		changed, err := api.join(t.Context(), id, userID)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(changed, []string{userID}) {
			t.Errorf("users the join changed = %q, want %q", changed, userID)
		}
		if got := readProjectMembers(t, api, id); !slices.Equal(got, want) {
			t.Fatalf("members after the join = %q, want %q", got, want)
		}

		changed, err = api.leave(t.Context(), id, userID)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(changed, []string{userID}) {
			t.Errorf("users the leave changed = %q, want %q", changed, userID)
		}
		if got := readProjectMembers(t, api, id); !slices.Equal(got, before) {
			t.Errorf("members after the leave = %q, want %q", got, before)
		}
	})
}

func TestProjectPurge(t *testing.T) {
	runProjectScenario(t, "project.purge", func(t *testing.T, s *Scenario, protocol Protocol) {
		id := createReadyProject(t, s, projectCallerDomain(t, s))
		if err := newProjectAPI(s, PhaseSetup, ProtocolREST).softDelete(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		api := newProjectAPI(s, PhaseScenario, protocol)
		match := map[string]any{"id": map[string]any{"equals": id}}
		// The list shows the deleted project, so that its absence later tells of the purge.
		deleted, err := api.list(t.Context(), match)
		if err != nil {
			t.Fatal(err)
		}
		if len(deleted) != 1 {
			t.Fatalf("projects before the purge = %+v, want the deleted one", deleted)
		}
		if err := api.purge(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		if err := api.waitGone(t.Context(), match); err != nil {
			t.Fatal(err)
		}
	})
}

func runProjectScenario(t *testing.T, name string, body func(*testing.T, *Scenario, Protocol)) {
	t.Helper()
	for _, protocol := range []Protocol{ProtocolGraphQL, ProtocolREST} {
		t.Run(string(protocol), func(t *testing.T) {
			RunScenario(t, name, protocol, func(t *testing.T, s *Scenario) {
				body(t, s, protocol)
			})
		})
	}
}

// projectCallerDomain returns the domain of the caller, where the scenario makes its project and
// users.
func projectCallerDomain(t *testing.T, s *Scenario) string {
	t.Helper()
	var me struct {
		DomainID string `json:"domain_id"`
	}
	if err := s.Call(PhaseSetup).REST(t.Context(), Route{Method: http.MethodGet, Path: "/v2/users/my"}, nil, &me); err != nil {
		t.Fatal(err)
	}
	return me.DomainID
}

func newProjectValues(s *Scenario, domainID string) projectValues {
	name := s.Name("it-project")
	return projectValues{domainID: domainID, name: name, description: "API scenario " + name, integrationName: "ext-" + name}
}

// createScenarioProject creates a project that the cleanup purges.
func createScenarioProject(t *testing.T, s *Scenario, api projectAPI, values projectValues) string {
	t.Helper()
	var id string
	// Registered before the request: the server may create it and the response be lost. The id
	// finds a project that the scenario renamed.
	Cleanup(t, func(ctx context.Context) error {
		match := map[string]any{"name": map[string]any{"equals": values.name}}
		if id != "" {
			match = map[string]any{"id": map[string]any{"equals": id}}
		}
		return newProjectAPI(s, PhaseCleanup, ProtocolREST).remove(ctx, match)
	})
	id, err := api.create(t.Context(), values)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// createReadyProject prepares a project.
func createReadyProject(t *testing.T, s *Scenario, domainID string) string {
	t.Helper()
	return createScenarioProject(t, s, newProjectAPI(s, PhaseSetup, ProtocolREST), newProjectValues(s, domainID))
}

// createProjectMemberUser prepares a user that the cleanup purges. The password is new for each run.
func createProjectMemberUser(t *testing.T, s *Scenario, domainID string) string {
	t.Helper()
	name := s.Name("it-project-user")
	Cleanup(t, func(ctx context.Context) error {
		return removeProjectMemberUser(ctx, s.Call(PhaseCleanup), name)
	})
	password := rand.Text()
	s.Secret(password)
	in := map[string]any{"domain_id": domainID, "username": name, "email": name + "@example.com", "password": password}
	var created struct {
		ID string `json:"id"`
	}
	if err := s.Call(PhaseSetup).REST(t.Context(), Route{Method: http.MethodPost, Path: "/v2/users"}, in, &created); err != nil {
		t.Fatal(err)
	}
	return created.ID
}

// removeProjectMemberUser purges the user of the name, if any, and waits until it is gone.
func removeProjectMemberUser(ctx context.Context, c Caller, username string) error {
	type user struct {
		ID           string `json:"id"`
		State        string `json:"state"`
		DesiredState string `json:"desired_state"`
	}
	find := func(ctx context.Context) ([]user, error) {
		var page struct {
			Items []user `json:"items"`
		}
		filter := map[string]any{
			"username": map[string]any{"equals": username},
			"state":    map[string]any{"in": []string{projectReady, projectDeleted, projectPurging}},
		}
		err := c.REST(ctx, Route{Method: http.MethodPost, Path: "/v2/users/search"}, map[string]any{"filter": filter}, &page)
		return page.Items, err
	}
	found, err := find(ctx)
	if err != nil {
		return err
	}
	for _, u := range found {
		at := func(suffix string) Route {
			return Route{Method: http.MethodPost, Path: "/v2/users/{user_id}" + suffix, Args: []string{u.ID}}
		}
		if u.State == projectPurging || u.DesiredState == projectPurgeRequested {
			continue
		}
		if u.State != projectDeleted {
			if err := c.REST(ctx, at("/delete"), nil, nil); err != nil {
				return err
			}
		}
		if err := c.REST(ctx, at("/purge"), nil, nil); err != nil {
			return err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, projectStateTimeout)
	defer cancel()
	var last []user
	err = Wait(ctx, func(ctx context.Context) (bool, error) {
		got, err := find(ctx)
		if err != nil {
			return false, err
		}
		last = got
		return len(got) == 0, nil
	})
	if err != nil {
		return fmt.Errorf("users %+v remain: %w", last, err)
	}
	return nil
}

func readProject(t *testing.T, api projectAPI, id string) scenarioProject {
	t.Helper()
	got, err := api.read(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func readProjectMembers(t *testing.T, api projectAPI, id string) []string {
	t.Helper()
	got, err := api.members(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func projectRoute(method, id, suffix string) Route {
	return Route{Method: method, Path: "/v2/projects/{project_id}" + suffix, Args: []string{id}}
}

func (a projectAPI) create(ctx context.Context, values projectValues) (string, error) {
	var created scenarioProject
	if a.protocol == ProtocolREST {
		body := map[string]any{
			"domain_id": values.domainID, "name": values.name, "description": values.description,
			"integration_name": values.integrationName,
		}
		err := a.c.REST(ctx, Route{Method: http.MethodPost, Path: "/v2/projects"}, body, &created)
		return created.ID, err
	}
	body := map[string]any{
		"domainId": values.domainID, "name": values.name, "description": values.description,
		"integrationName": values.integrationName,
	}
	err := a.c.GraphQL(ctx, Operation{
		Field:     "createProject",
		Query:     `mutation($input: CreateProjectInput!) { createProject(input: $input) { id: entityId } }`,
		Variables: map[string]any{"input": body},
	}, &created)
	return created.ID, err
}

func (a projectAPI) read(ctx context.Context, id string) (scenarioProject, error) {
	var got scenarioProject
	if a.protocol == ProtocolREST {
		err := a.c.REST(ctx, projectRoute(http.MethodGet, id, ""), nil, &got)
		return got, err
	}
	err := a.c.GraphQL(ctx, Operation{
		Field:     "project",
		Query:     `query($id: UUID!) { project(id: $id) { ` + projectSelection + ` } }`,
		Variables: map[string]any{"id": id},
	}, &got)
	return got.projectLowerEnums(), err
}

func (a projectAPI) update(ctx context.Context, id string, values projectValues) error {
	if a.protocol == ProtocolREST {
		body := map[string]any{
			"name": values.name, "description": values.description, "integration_name": values.integrationName,
		}
		return a.c.REST(ctx, projectRoute(http.MethodPatch, id, ""), body, nil)
	}
	body := map[string]any{
		"name": values.name, "description": values.description, "integrationName": values.integrationName,
	}
	return a.c.GraphQL(ctx, Operation{
		Field:     "updateProject",
		Query:     `mutation($id: UUID!, $input: UpdateProjectInput!) { updateProject(id: $id, input: $input) { entityId } }`,
		Variables: map[string]any{"id": id, "input": body},
	}, nil)
}

// join adds the user to the project and returns the users the request changed.
func (a projectAPI) join(ctx context.Context, id, userID string) ([]string, error) {
	if a.protocol == ProtocolREST {
		var got struct {
			ChangedUserIDs []string `json:"changed_user_ids"`
		}
		err := a.c.REST(ctx, projectRoute(http.MethodPost, id, "/users/join"), map[string]any{"user_ids": []string{userID}}, &got)
		return got.ChangedUserIDs, err
	}
	var got struct {
		ChangedUserIDs []string `json:"changedUserIds"`
	}
	err := a.c.GraphQL(ctx, Operation{
		Field:     "joinProjectUsers",
		Query:     `mutation($id: UUID!, $input: JoinProjectUsersInput!) { joinProjectUsers(id: $id, input: $input) { changedUserIds } }`,
		Variables: map[string]any{"id": id, "input": map[string]any{"userIds": []string{userID}}},
	}, &got)
	return got.ChangedUserIDs, err
}

// leave removes the user from the project and returns the users the request changed.
func (a projectAPI) leave(ctx context.Context, id, userID string) ([]string, error) {
	if a.protocol == ProtocolREST {
		var got struct {
			ChangedUserIDs []string `json:"changed_user_ids"`
		}
		err := a.c.REST(ctx, projectRoute(http.MethodPost, id, "/users/leave"), map[string]any{"user_ids": []string{userID}}, &got)
		return got.ChangedUserIDs, err
	}
	var got struct {
		ChangedUserIDs []string `json:"changedUserIds"`
	}
	err := a.c.GraphQL(ctx, Operation{
		Field:     "leaveProjectUsers",
		Query:     `mutation($id: UUID!, $input: LeaveProjectUsersInput!) { leaveProjectUsers(id: $id, input: $input) { changedUserIds } }`,
		Variables: map[string]any{"id": id, "input": map[string]any{"userIds": []string{userID}}},
	}, &got)
	return got.ChangedUserIDs, err
}

// members returns the ids of the users of the project, sorted.
func (a projectAPI) members(ctx context.Context, id string) ([]string, error) {
	var page struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	var err error
	if a.protocol == ProtocolREST {
		body := map[string]any{"scope": map[string]any{"project_ids": []string{id}}}
		err = a.c.REST(ctx, Route{Method: http.MethodPost, Path: "/v2/users/scoped/search"}, body, &page)
	} else {
		err = a.c.GraphQL(ctx, Operation{
			Field:     "scopedUsers",
			Query:     `query($scope: UserScope!) { scopedUsers(scope: $scope) { items { id: entityId } } }`,
			Variables: map[string]any{"scope": map[string]any{"projectIds": []string{id}}},
		}, &page)
	}
	ids := []string{}
	for _, item := range page.Items {
		ids = append(ids, item.ID)
	}
	slices.Sort(ids)
	return ids, err
}

func (a projectAPI) softDelete(ctx context.Context, id string) error {
	if a.protocol == ProtocolREST {
		return a.c.REST(ctx, projectRoute(http.MethodPost, id, "/delete"), nil, nil)
	}
	return a.c.GraphQL(ctx, Operation{
		Field:     "deleteProject",
		Query:     `mutation($id: UUID!) { deleteProject(id: $id) { state } }`,
		Variables: map[string]any{"id": id},
	}, nil)
}

// purge requests the permanent deletion, which the worker finishes later.
func (a projectAPI) purge(ctx context.Context, id string) error {
	if a.protocol == ProtocolREST {
		return a.c.REST(ctx, projectRoute(http.MethodPost, id, "/purge"), nil, nil)
	}
	return a.c.GraphQL(ctx, Operation{
		Field:     "purgeProject",
		Query:     `mutation($id: UUID!) { purgeProject(id: $id) { desiredState } }`,
		Variables: map[string]any{"id": id},
	}, nil)
}

// list returns the projects that match the filter, in any state: the search leaves all but the
// ready ones out without a state. match holds keys of the protocol's filter.
func (a projectAPI) list(ctx context.Context, match map[string]any) ([]scenarioProject, error) {
	states := []string{projectReady, projectDeleted, projectPurging}
	if a.protocol == ProtocolGraphQL {
		for i, state := range states {
			states[i] = strings.ToUpper(state)
		}
	}
	filter := map[string]any{"state": map[string]any{"in": states}}
	for key, value := range match {
		if key == "id" && a.protocol == ProtocolGraphQL {
			key = "entityId"
		}
		filter[key] = value
	}
	var page struct {
		Items []scenarioProject `json:"items"`
	}
	if a.protocol == ProtocolREST {
		err := a.c.REST(ctx, Route{Method: http.MethodPost, Path: "/v2/projects/search"}, map[string]any{"filter": filter}, &page)
		return page.Items, err
	}
	err := a.c.GraphQL(ctx, Operation{
		Field:     "adminProjects",
		Query:     `query($filter: AdminProjectFilter) { adminProjects(filter: $filter) { items { ` + projectSelection + ` } } }`,
		Variables: map[string]any{"filter": filter},
	}, &page)
	for i := range page.Items {
		page.Items[i] = page.Items[i].projectLowerEnums()
	}
	return page.Items, err
}

// waitGone lists the projects until none matches, and tells the state it saw last when the time is up.
func (a projectAPI) waitGone(ctx context.Context, match map[string]any) error {
	ctx, cancel := context.WithTimeout(ctx, projectStateTimeout)
	defer cancel()
	var last []scenarioProject
	err := Wait(ctx, func(ctx context.Context) (bool, error) {
		got, err := a.list(ctx, match)
		if err != nil {
			return false, err
		}
		last = got
		return len(got) == 0, nil
	})
	if err != nil {
		return fmt.Errorf("projects %+v remain: %w", last, err)
	}
	return nil
}

// remove purges the projects that match from whatever state they are in, and waits until they are
// gone.
func (a projectAPI) remove(ctx context.Context, match map[string]any) error {
	found, err := a.list(ctx, match)
	if err != nil {
		return err
	}
	for _, p := range found {
		err = errors.Join(err, a.removeOne(ctx, p))
	}
	if err != nil {
		return err
	}
	return a.waitGone(ctx, match)
}

func (a projectAPI) removeOne(ctx context.Context, p scenarioProject) error {
	if p.State == projectPurging || p.DesiredState == projectPurgeRequested {
		return nil
	}
	if p.State != projectDeleted {
		if err := a.softDelete(ctx, p.ID); err != nil {
			return err
		}
	}
	return a.purge(ctx, p.ID)
}
