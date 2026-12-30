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
	userStateTimeout = 2 * time.Minute

	userReady   = "ready"
	userDeleted = "deleted"
	userPurging = "purging"

	userPurgeRequested = "purged"
	userRoleUser       = "user"

	userSelection = `id: entityId username email full_name: fullName description role domain_id: domainId ` +
		`allowed_client_ips: allowedClientIps state desired_state: desiredState`
)

// scenarioUser is a user as both protocols answer it. The values of the enums are in lower case.
type scenarioUser struct {
	ID               string   `json:"id"`
	Username         string   `json:"username"`
	Email            string   `json:"email"`
	FullName         string   `json:"full_name"`
	Description      string   `json:"description"`
	Role             string   `json:"role"`
	DomainID         string   `json:"domain_id"`
	AllowedClientIPs []string `json:"allowed_client_ips"`
	State            string   `json:"state"`
	DesiredState     string   `json:"desired_state"`
}

func (u scenarioUser) lowerEnums() scenarioUser {
	u.Role = strings.ToLower(u.Role)
	u.State = strings.ToLower(u.State)
	u.DesiredState = strings.ToLower(u.DesiredState)
	return u
}

// userInput is the values of a user to create, without the password.
type userInput struct {
	domainID    string
	username    string
	email       string
	fullName    string
	description string
}

// userAPI makes the user calls of one phase with one protocol.
type userAPI struct {
	c        Caller
	protocol Protocol
}

func newUserAPI(s *Scenario, phase Phase, protocol Protocol) userAPI {
	return userAPI{c: s.Call(phase), protocol: protocol}
}

func TestUserCreate(t *testing.T) {
	runUserScenario(t, "user.create", func(t *testing.T, s *Scenario, protocol Protocol) {
		api := newUserAPI(s, PhaseScenario, protocol)
		in := newUserInput(t, s)
		id := createScenarioUser(t, s, api, in)
		got := readUser(t, api, id)
		want := scenarioUser{
			ID: id, Username: in.username, Email: in.email, FullName: in.fullName, Description: in.description,
			Role: userRoleUser, DomainID: in.domainID, State: userReady,
		}
		if !equalUsers(got, want) {
			t.Errorf("user = %+v, want %+v", got, want)
		}
	})
}

func TestUserEdit(t *testing.T) {
	runUserScenario(t, "user.edit", func(t *testing.T, s *Scenario, protocol Protocol) {
		id := createReadyUser(t, s)
		api, fullName := newUserAPI(s, PhaseScenario, protocol), s.Name("Edited")
		if err := api.update(t.Context(), id, map[string]any{"full_name": fullName}); err != nil {
			t.Fatal(err)
		}
		if got := readUser(t, api, id); got.FullName != fullName {
			t.Errorf("full name = %q, want %q", got.FullName, fullName)
		}
	})
}

func TestUserRestrictIP(t *testing.T) {
	runUserScenario(t, "user.restrict-ip", func(t *testing.T, s *Scenario, protocol Protocol) {
		id := createReadyUser(t, s)
		api := newUserAPI(s, PhaseScenario, protocol)
		// Networks of the documentation ranges (RFC 5737), with no host bit.
		want := []string{"192.0.2.0/24", "198.51.100.7/32"}
		if err := api.update(t.Context(), id, map[string]any{"allowed_client_ips": want}); err != nil {
			t.Fatal(err)
		}
		got := readUser(t, api, id).AllowedClientIPs
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("allowed client IPs = %q, want %q", got, want)
		}
	})
}

func TestUserDeleteRestore(t *testing.T) {
	runUserScenario(t, "user.delete-restore", func(t *testing.T, s *Scenario, protocol Protocol) {
		id := createReadyUser(t, s)
		api := newUserAPI(s, PhaseScenario, protocol)
		if err := api.softDelete(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		if got := readUser(t, api, id); got.State != userDeleted {
			t.Fatalf("state = %q, want %q", got.State, userDeleted)
		}
		if err := api.restore(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		if got := readUser(t, api, id); got.State != userReady {
			t.Errorf("state = %q, want %q", got.State, userReady)
		}
	})
}

func TestUserPurge(t *testing.T) {
	runUserScenario(t, "user.purge", func(t *testing.T, s *Scenario, protocol Protocol) {
		id := createReadyUser(t, s)
		if err := newUserAPI(s, PhaseSetup, ProtocolREST).softDelete(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		api := newUserAPI(s, PhaseScenario, protocol)
		match := map[string]any{"id": map[string]any{"equals": id}}
		// The list shows the deleted user, so that its absence later tells of the purge.
		deleted, err := api.list(t.Context(), match)
		if err != nil {
			t.Fatal(err)
		}
		if len(deleted) != 1 {
			t.Fatalf("users before the purge = %+v, want the deleted one", deleted)
		}
		if err := api.purge(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		if err := api.waitGone(t.Context(), match); err != nil {
			t.Fatal(err)
		}
	})
}

func runUserScenario(t *testing.T, name string, body func(*testing.T, *Scenario, Protocol)) {
	t.Helper()
	for _, protocol := range []Protocol{ProtocolGraphQL, ProtocolREST} {
		t.Run(string(protocol), func(t *testing.T) {
			RunScenario(t, name, protocol, func(t *testing.T, s *Scenario) {
				body(t, s, protocol)
			})
		})
	}
}

// newUserInput returns the values of a user in the domain of the caller.
func newUserInput(t *testing.T, s *Scenario) userInput {
	t.Helper()
	var me scenarioUser
	if err := s.Call(PhaseSetup).REST(t.Context(), Route{Method: http.MethodGet, Path: "/v2/users/my"}, nil, &me); err != nil {
		t.Fatal(err)
	}
	name := s.Name("it-user")
	return userInput{
		domainID: me.DomainID, username: name, email: name + "@example.com",
		fullName: "Full " + name, description: "API scenario user",
	}
}

// createScenarioUser creates a user that the cleanup purges. The password is new for each run.
func createScenarioUser(t *testing.T, s *Scenario, api userAPI, in userInput) string {
	t.Helper()
	// Registered before the request: the server may create it and the response be lost.
	Cleanup(t, func(ctx context.Context) error {
		return newUserAPI(s, PhaseCleanup, ProtocolREST).remove(ctx, map[string]any{"username": map[string]any{"equals": in.username}})
	})
	password := rand.Text()
	s.Secret(password)
	id, err := api.create(t.Context(), in, password)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// createReadyUser prepares a user.
func createReadyUser(t *testing.T, s *Scenario) string {
	t.Helper()
	return createScenarioUser(t, s, newUserAPI(s, PhaseSetup, ProtocolREST), newUserInput(t, s))
}

func readUser(t *testing.T, api userAPI, id string) scenarioUser {
	t.Helper()
	got, err := api.read(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func equalUsers(a, b scenarioUser) bool {
	return a.ID == b.ID && a.Username == b.Username && a.Email == b.Email && a.FullName == b.FullName &&
		a.Description == b.Description && a.Role == b.Role && a.DomainID == b.DomainID &&
		slices.Equal(a.AllowedClientIPs, b.AllowedClientIPs) && a.State == b.State && a.DesiredState == b.DesiredState
}

func userRoute(method, id, suffix string) Route {
	return Route{Method: method, Path: "/v2/users/{user_id}" + suffix, Args: []string{id}}
}

func (a userAPI) create(ctx context.Context, in userInput, password string) (string, error) {
	if a.protocol == ProtocolREST {
		body := map[string]any{
			"domain_id": in.domainID, "username": in.username, "email": in.email, "password": password,
			"full_name": in.fullName, "description": in.description,
		}
		var created scenarioUser
		err := a.c.REST(ctx, Route{Method: http.MethodPost, Path: "/v2/users"}, body, &created)
		return created.ID, err
	}
	body := map[string]any{
		"domainId": in.domainID, "username": in.username, "email": in.email, "password": password,
		"fullName": in.fullName, "description": in.description,
	}
	var created scenarioUser
	err := a.c.GraphQL(ctx, Operation{
		Field:     "createUser",
		Query:     `mutation($input: CreateUserInput!) { createUser(input: $input) { id: entityId } }`,
		Variables: map[string]any{"input": body},
	}, &created)
	return created.ID, err
}

func (a userAPI) read(ctx context.Context, id string) (scenarioUser, error) {
	var got scenarioUser
	if a.protocol == ProtocolREST {
		err := a.c.REST(ctx, userRoute(http.MethodGet, id, ""), nil, &got)
		return got, err
	}
	err := a.c.GraphQL(ctx, Operation{
		Field:     "user",
		Query:     `query($id: UUID!) { user(id: $id) { ` + userSelection + ` } }`,
		Variables: map[string]any{"id": id},
	}, &got)
	return got.lowerEnums(), err
}

// update changes the values; the keys are those of REST, and GraphQL sends their camel case.
func (a userAPI) update(ctx context.Context, id string, values map[string]any) error {
	if a.protocol == ProtocolREST {
		return a.c.REST(ctx, userRoute(http.MethodPatch, id, ""), values, nil)
	}
	names := map[string]string{"full_name": "fullName", "allowed_client_ips": "allowedClientIps"}
	in := map[string]any{}
	for key, value := range values {
		name, ok := names[key]
		if !ok {
			return fmt.Errorf("no GraphQL field is known for %q", key)
		}
		in[name] = value
	}
	return a.c.GraphQL(ctx, Operation{
		Field:     "updateUser",
		Query:     `mutation($id: UUID!, $input: UpdateUserInput!) { updateUser(id: $id, input: $input) { entityId } }`,
		Variables: map[string]any{"id": id, "input": in},
	}, nil)
}

func (a userAPI) softDelete(ctx context.Context, id string) error {
	if a.protocol == ProtocolREST {
		return a.c.REST(ctx, userRoute(http.MethodPost, id, "/delete"), nil, nil)
	}
	return a.c.GraphQL(ctx, Operation{
		Field:     "deleteUser",
		Query:     `mutation($id: UUID!) { deleteUser(id: $id) { state } }`,
		Variables: map[string]any{"id": id},
	}, nil)
}

func (a userAPI) restore(ctx context.Context, id string) error {
	if a.protocol == ProtocolREST {
		return a.c.REST(ctx, userRoute(http.MethodPost, id, "/restore"), nil, nil)
	}
	return a.c.GraphQL(ctx, Operation{
		Field:     "restoreUser",
		Query:     `mutation($id: UUID!) { restoreUser(id: $id) { state } }`,
		Variables: map[string]any{"id": id},
	}, nil)
}

// purge requests the permanent deletion, which the worker finishes later.
func (a userAPI) purge(ctx context.Context, id string) error {
	if a.protocol == ProtocolREST {
		return a.c.REST(ctx, userRoute(http.MethodPost, id, "/purge"), nil, nil)
	}
	return a.c.GraphQL(ctx, Operation{
		Field:     "purgeUser",
		Query:     `mutation($id: UUID!) { purgeUser(id: $id) { desiredState } }`,
		Variables: map[string]any{"id": id},
	}, nil)
}

// list returns the users that match the filter, in any state: the search leaves all but the ready
// ones out without a state. match holds keys of the REST filter; GraphQL names id entityId.
func (a userAPI) list(ctx context.Context, match map[string]any) ([]scenarioUser, error) {
	states := []string{userReady, userDeleted, userPurging}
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
		Items []scenarioUser `json:"items"`
	}
	if a.protocol == ProtocolREST {
		err := a.c.REST(ctx, Route{Method: http.MethodPost, Path: "/v2/users/search"}, map[string]any{"filter": filter}, &page)
		return page.Items, err
	}
	err := a.c.GraphQL(ctx, Operation{
		Field:     "adminUsers",
		Query:     `query($filter: AdminUserFilter) { adminUsers(filter: $filter) { items { ` + userSelection + ` } } }`,
		Variables: map[string]any{"filter": filter},
	}, &page)
	for i := range page.Items {
		page.Items[i] = page.Items[i].lowerEnums()
	}
	return page.Items, err
}

// waitGone lists the users until none matches, and tells the state it saw last when the time is up.
func (a userAPI) waitGone(ctx context.Context, match map[string]any) error {
	ctx, cancel := context.WithTimeout(ctx, userStateTimeout)
	defer cancel()
	var last []scenarioUser
	err := Wait(ctx, func(ctx context.Context) (bool, error) {
		got, err := a.list(ctx, match)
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

// remove purges the users that match from whatever state they are in, and waits until they are gone.
func (a userAPI) remove(ctx context.Context, match map[string]any) error {
	found, err := a.list(ctx, match)
	if err != nil {
		return err
	}
	for _, u := range found {
		err = errors.Join(err, a.removeOne(ctx, u))
	}
	if err != nil {
		return err
	}
	return a.waitGone(ctx, match)
}

func (a userAPI) removeOne(ctx context.Context, u scenarioUser) error {
	if u.State == userPurging || u.DesiredState == userPurgeRequested {
		return nil
	}
	if u.State != userDeleted {
		if err := a.softDelete(ctx, u.ID); err != nil {
			return err
		}
	}
	return a.purge(ctx, u.ID)
}
