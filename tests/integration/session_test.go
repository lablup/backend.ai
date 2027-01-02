//go:build integration

package integration

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"strings"
	"testing"
	"time"
)

const (
	sessionStateTimeout = 3 * time.Minute

	sessionTypeInteractive = "interactive"
	sessionTypeBatch       = "batch"

	sessionRunning    = "running"
	sessionTerminated = "terminated"
	sessionCancelled  = "cancelled"

	sessionSuccess = "success"
)

// scenarioSession is a session as both protocols answer it. The values of the enums are in lower
// case.
type scenarioSession struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	State  string `json:"state"`
	Result string `json:"result"`
}

func (s scenarioSession) ended() bool {
	return s.State == sessionTerminated || s.State == sessionCancelled
}

// sessionAPI makes the session calls of one phase with one protocol.
type sessionAPI struct {
	c        Caller
	protocol Protocol
}

type sessionSpec struct {
	name        string
	sessionType string
	// command is the startup command of a batch session.
	command string
	// restFields are more fields of the body of a REST create.
	restFields map[string]any
}

func TestSessionCreateInteractive(t *testing.T) {
	runSessionScenario(t, "session.create-interactive", func(t *testing.T, s *Scenario, protocol Protocol) {
		api := sessionAPI{c: s.Call(PhaseScenario), protocol: protocol}
		id := createSession(t, s, api, sessionSpec{name: s.Name("it-ses-inter"), sessionType: sessionTypeInteractive})
		awaitRunningSession(t, api, id)
	})
}

func TestSessionCreateBatch(t *testing.T) {
	runSessionScenario(t, "session.create-batch", func(t *testing.T, s *Scenario, protocol Protocol) {
		api := sessionAPI{c: s.Call(PhaseScenario), protocol: protocol}
		id := createSession(t, s, api, sessionSpec{name: s.Name("it-ses-batch"), sessionType: sessionTypeBatch, command: "sleep 3"})
		got, err := api.wait(t.Context(), id, scenarioSession.ended)
		if err != nil {
			t.Fatal(err)
		}
		if got.State != sessionTerminated || got.Result != sessionSuccess {
			t.Errorf("state, result = %q, %q, want %q, %q", got.State, got.Result, sessionTerminated, sessionSuccess)
		}
	})
}

func TestSessionRename(t *testing.T) {
	runSessionScenario(t, "session.rename", func(t *testing.T, s *Scenario, protocol Protocol) {
		id := createRunningSession(t, s)
		api, name := sessionAPI{c: s.Call(PhaseScenario), protocol: protocol}, s.Name("it-ses-renamed")
		if err := api.rename(t.Context(), id, name); err != nil {
			t.Fatal(err)
		}
		got, err := api.read(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		if got.Name != name {
			t.Errorf("name = %q, want %q", got.Name, name)
		}
	})
}

func TestSessionTerminate(t *testing.T) {
	runSessionScenario(t, "session.terminate", func(t *testing.T, s *Scenario, protocol Protocol) {
		id := createRunningSession(t, s)
		api := sessionAPI{c: s.Call(PhaseScenario), protocol: protocol}
		if err := api.terminate(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		got, err := api.wait(t.Context(), id, scenarioSession.ended)
		if err != nil {
			t.Fatal(err)
		}
		if got.State != sessionTerminated {
			t.Errorf("state = %q, want %q", got.State, sessionTerminated)
		}
	})
}

func runSessionScenario(t *testing.T, name string, body func(*testing.T, *Scenario, Protocol)) {
	t.Helper()
	for _, protocol := range []Protocol{ProtocolGraphQL, ProtocolREST} {
		t.Run(string(protocol), func(t *testing.T) {
			RunScenario(t, name, protocol, func(t *testing.T, s *Scenario) {
				body(t, s, protocol)
			})
		})
	}
}

// createSession creates a session that the cleanup terminates.
func createSession(t *testing.T, s *Scenario, api sessionAPI, spec sessionSpec) string {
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
	var id string
	// Registered before the request: the server may create it and the response be lost.
	Cleanup(t, func(ctx context.Context) error {
		c := s.Call(PhaseCleanup)
		remover := sessionAPI{c: c, protocol: ProtocolREST}
		if id != "" {
			return remover.remove(ctx, id)
		}
		ids, err := c.IDsByName(ctx, "/v2/sessions/my/search", spec.name)
		for _, found := range ids {
			err = errors.Join(err, remover.remove(ctx, found))
		}
		return err
	})
	resources := func(nameKey string) []map[string]string {
		return []map[string]string{
			{nameKey: "cpu", "quantity": "0.1"},
			{nameKey: "mem", "quantity": "67108864"},
		}
	}
	switch api.protocol {
	case ProtocolGraphQL:
		if spec.restFields != nil {
			t.Fatal("restFields are of a REST create")
		}
		in := map[string]any{
			"projectId": project, "resourceGroupId": group, "imageId": image, "name": spec.name,
			"sessionType": strings.ToUpper(spec.sessionType), "resources": resources("slotName"),
		}
		if spec.command != "" {
			in["batch"] = map[string]any{"startupCommand": spec.command}
		}
		var created struct {
			EntityID string `json:"entityId"`
		}
		err = api.c.GraphQL(ctx, Operation{
			Field:     "createSession",
			Query:     `mutation($input: CreateSessionInput!) { createSession(input: $input) { entityId } }`,
			Variables: map[string]any{"input": in},
		}, &created)
		id = created.EntityID
	case ProtocolREST:
		in := map[string]any{
			"project_id": project, "resource_group_id": group, "image_id": image, "name": spec.name,
			"session_type": spec.sessionType, "resources": resources("slot_name"),
		}
		if spec.command != "" {
			in["batch"] = map[string]any{"startup_command": spec.command}
		}
		maps.Copy(in, spec.restFields)
		var created scenarioSession
		err = api.c.REST(ctx, Route{Method: http.MethodPost, Path: "/v2/sessions"}, in, &created)
		id = created.ID
	}
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// createRunningSession prepares an interactive session that is running.
func createRunningSession(t *testing.T, s *Scenario) string {
	t.Helper()
	setup := sessionAPI{c: s.Call(PhaseSetup), protocol: ProtocolREST}
	id := createSession(t, s, setup, sessionSpec{name: s.Name("it-ses"), sessionType: sessionTypeInteractive})
	awaitRunningSession(t, setup, id)
	return id
}

// awaitRunningSession waits for the session to run and fails the test when it ends instead.
func awaitRunningSession(t *testing.T, api sessionAPI, id string) {
	t.Helper()
	got, err := api.wait(t.Context(), id, func(s scenarioSession) bool {
		return s.State == sessionRunning || s.ended()
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.State != sessionRunning {
		t.Fatalf("state = %q, result = %q, want state %q", got.State, got.Result, sessionRunning)
	}
}

// wait reads the session until done, and tells the state it saw last when the time is up.
func (a sessionAPI) wait(ctx context.Context, id string, done func(scenarioSession) bool) (scenarioSession, error) {
	ctx, cancel := context.WithTimeout(ctx, sessionStateTimeout)
	defer cancel()
	var last scenarioSession
	err := Wait(ctx, func(ctx context.Context) (bool, error) {
		got, err := a.read(ctx, id)
		if err != nil {
			return false, err
		}
		last = got
		return done(got), nil
	})
	if err != nil {
		return last, fmt.Errorf("session %s, last state %q, result %q: %w", id, last.State, last.Result, err)
	}
	return last, nil
}

func sessionRoute(method, id, suffix string) Route {
	return Route{Method: method, Path: "/v2/sessions/{session_id}" + suffix, Args: []string{id}}
}

func (a sessionAPI) read(ctx context.Context, id string) (scenarioSession, error) {
	var got scenarioSession
	var err error
	switch a.protocol {
	case ProtocolGraphQL:
		err = a.c.GraphQL(ctx, Operation{
			Field:     "session",
			Query:     `query($id: UUID!) { session(id: $id) { name state result } }`,
			Variables: map[string]any{"id": id},
		}, &got)
		got.ID = id
		got.State, got.Result = strings.ToLower(got.State), strings.ToLower(got.Result)
	case ProtocolREST:
		err = a.c.REST(ctx, sessionRoute(http.MethodGet, id, ""), nil, &got)
	}
	return got, err
}

func (a sessionAPI) rename(ctx context.Context, id, name string) error {
	in := map[string]any{"name": name}
	var err error
	switch a.protocol {
	case ProtocolGraphQL:
		err = a.c.GraphQL(ctx, Operation{
			Field:     "updateSession",
			Query:     `mutation($id: UUID!, $input: UpdateSessionInput!) { updateSession(id: $id, input: $input) { name } }`,
			Variables: map[string]any{"id": id, "input": in},
		}, nil)
	case ProtocolREST:
		err = a.c.REST(ctx, sessionRoute(http.MethodPatch, id, ""), in, nil)
	}
	return err
}

func (a sessionAPI) terminate(ctx context.Context, id string) error {
	var err error
	switch a.protocol {
	case ProtocolGraphQL:
		err = a.c.GraphQL(ctx, Operation{
			Field:     "terminateSession",
			Query:     `mutation($id: UUID!) { terminateSession(id: $id) { desiredState } }`,
			Variables: map[string]any{"id": id},
		}, nil)
	case ProtocolREST:
		err = a.c.REST(ctx, sessionRoute(http.MethodPost, id, "/terminate"), map[string]any{}, nil)
	}
	return err
}

// remove terminates the session and waits for its end. Sessions have no delete API, so the row
// stays.
func (a sessionAPI) remove(ctx context.Context, id string) error {
	if err := a.terminate(ctx, id); err != nil {
		return err
	}
	_, err := a.wait(ctx, id, scenarioSession.ended)
	return err
}
