package sessionlogsrest_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	sessionlogsrest "github.com/lablup/backend.ai/internal/api/rest/sessionlogs"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	deploymententity "github.com/lablup/backend.ai/internal/domain/entity/deployment"
	"github.com/lablup/backend.ai/internal/domain/logquery"
	"github.com/lablup/backend.ai/internal/domain/sessionlog"
)

const (
	scopedPath = "/v2/session-logs/scoped/search/cursor"
	adminPath  = "/v2/session-logs/search/cursor"

	sessionID = "0192a000-0000-7000-8000-000000000001"
	kernelID  = "0192a000-0000-7000-8000-000000000002"
)

// fakeRunner records the last query and answers result or err.
type fakeRunner struct {
	scope  sessionlog.Scope
	input  sessionlog.Input
	calls  int
	result sessionlog.Result
	err    error
}

func (f *fakeRunner) ScopedQuery(_ context.Context, scope sessionlog.Scope, in sessionlog.Input) (sessionlog.Result, error) {
	f.scope, f.input, f.calls = scope, in, f.calls+1
	return f.result, f.err
}

func (f *fakeRunner) AdminQuery(_ context.Context, in sessionlog.Input) (sessionlog.Result, error) {
	f.scope, f.input, f.calls = sessionlog.Scope{Kind: sessionlog.ScopeGlobal}, in, f.calls+1
	return f.result, f.err
}

func post(t *testing.T, runner *fakeRunner, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	sessionlogsrest.Mount(mux, "", runner, validate.New())
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestScopeNamesExactlyOneEntity(t *testing.T) {
	for name, body := range map[string]string{
		"two scopes": `{"scope":{"session_id":"` + sessionID + `","user_id":"` + sessionID + `"}}`,
		"no scope":   `{"scope":{}}`,
		"left out":   `{}`,
	} {
		runner := &fakeRunner{}
		rec := post(t, runner, scopedPath, body)
		if rec.Code != http.StatusBadRequest || runner.calls != 0 {
			t.Errorf("%s: status %d, %d calls: %s", name, rec.Code, runner.calls, rec.Body)
		}
	}
}

func TestSearchPassesTheConditionsToTheRunner(t *testing.T) {
	since := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	until := since.Add(time.Hour)
	limit := 5
	want := sessionlog.Input{
		Filter: logquery.Filter{
			Since: &since, Until: &until, Stream: logquery.StreamStderr, Contains: "oom",
			Kernels: []entity.KernelID{entity.NewFieldID[entity.KernelKind](uuid.MustParse(kernelID))},
		},
		Order: logquery.NewestFirst, Limit: &limit, Cursor: "next",
	}
	conditions := `"since":"2026-01-02T00:00:00Z","until":"2026-01-02T01:00:00Z","stream":"stderr","contains":"oom",` +
		`"kernel_ids":["` + kernelID + `"],"order":"newest_first","limit":5,"after":"next"`
	for _, c := range []struct {
		path, body string
		scope      sessionlog.Scope
	}{
		{scopedPath, `{"scope":{"project_id":"` + sessionID + `"},` + conditions + `}`, sessionlog.Scope{Kind: sessionlog.ScopeProject, ID: uuid.MustParse(sessionID)}},
		{adminPath, `{` + conditions + `}`, sessionlog.Scope{Kind: sessionlog.ScopeGlobal}},
	} {
		runner := &fakeRunner{}
		rec := post(t, runner, c.path, c.body)
		if rec.Code != http.StatusOK || runner.scope != c.scope || !reflect.DeepEqual(runner.input, want) {
			t.Errorf("%s: status %d, scope %v, input %+v: %s", c.path, rec.Code, runner.scope, runner.input, rec.Body)
		}
	}
}

func TestLinesWithoutTimeAndStreamLeaveThemOut(t *testing.T) {
	at := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	session := entity.NewID[entity.SessionKind](uuid.MustParse(sessionID))
	kernel := entity.NewFieldID[entity.KernelKind](uuid.MustParse(kernelID))
	runner := &fakeRunner{result: sessionlog.Result{HasNextPage: true, Lines: []sessionlog.Line{
		{Time: &at, SessionID: session, KernelID: kernel, Stream: logquery.StreamStdout, Body: "a", Cursor: "c1"},
		{SessionID: session, KernelID: kernel, Body: "b", Cursor: "c2"},
	}}}
	rec := post(t, runner, adminPath, `{}`)
	ids := `"kernel_id":"` + kernelID + `","replica_id":null,"session_id":"` + sessionID + `"`
	want := `{"edges":[{"cursor":"c1","node":{"body":"a",` + ids + `,"stream":"stdout","time":"2026-01-02T00:00:00Z"}},` +
		`{"cursor":"c2","node":{"body":"b",` + ids + `}}],` +
		`"page_info":{"end_cursor":"c2","has_next_page":true,"has_previous_page":false,"start_cursor":"c1"}}`
	if got := strings.TrimSpace(rec.Body.String()); rec.Code != http.StatusOK || got != want {
		t.Fatalf("status %d\n got %s\nwant %s", rec.Code, got, want)
	}
}

// The shared PageInfo writes a cursor left out as null.
func TestLinesWithoutCursorLeaveItOut(t *testing.T) {
	session := entity.NewID[entity.SessionKind](uuid.MustParse(sessionID))
	kernel := entity.NewFieldID[entity.KernelKind](uuid.MustParse(kernelID))
	runner := &fakeRunner{result: sessionlog.Result{Lines: []sessionlog.Line{
		{SessionID: session, KernelID: kernel, Body: "a"},
	}}}
	rec := post(t, runner, adminPath, `{}`)
	want := `{"edges":[{"node":{"body":"a","kernel_id":"` + kernelID + `","replica_id":null,"session_id":"` + sessionID + `"}}],` +
		`"page_info":{"end_cursor":null,"has_next_page":false,"has_previous_page":false,"start_cursor":null}}`
	if got := strings.TrimSpace(rec.Body.String()); rec.Code != http.StatusOK || got != want {
		t.Fatalf("status %d\n got %s\nwant %s", rec.Code, got, want)
	}
}

func TestErrorsOfTheRunnerKeepTheirStatus(t *testing.T) {
	cause := errors.New("cause")
	for name, c := range map[string]struct {
		err    error
		status int
	}{
		"invalid input":    {sessionlog.Invalid("bad"), http.StatusBadRequest},
		"forbidden":        {sessionlog.Forbidden(), http.StatusForbidden},
		"instance changed": {logquery.InstanceChanged(cause), http.StatusConflict},
		"store failed":     {logquery.Failed(cause), http.StatusBadGateway},
		"no store":         {logquery.NoStore(cause), http.StatusServiceUnavailable},
	} {
		if rec := post(t, &fakeRunner{err: c.err}, adminPath, `{}`); rec.Code != c.status {
			t.Errorf("%s: status %d, want %d", name, rec.Code, c.status)
		}
	}
}

func TestALineOfAReplicaWithoutASessionHasNullIDs(t *testing.T) {
	runner := &fakeRunner{result: sessionlog.Result{Lines: []sessionlog.Line{{Body: "served"}}}}
	rec := post(t, runner, adminPath, `{}`)
	for _, want := range []string{`"session_id":null`, `"kernel_id":null`} {
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), want) {
			t.Errorf("status %d, want %s: %s", rec.Code, want, rec.Body)
		}
	}
}

func TestSearchConvertsTheReplicas(t *testing.T) {
	replica := entity.NewID[deploymententity.ReplicaKind](uuid.MustParse(kernelID))
	runner := &fakeRunner{result: sessionlog.Result{Lines: []sessionlog.Line{{Body: "a", ReplicaID: replica}, {Body: "b"}}}}
	rec := post(t, runner, adminPath, `{"replica_ids":["`+kernelID+`"]}`)
	for _, want := range []string{`"replica_id":"` + kernelID + `"`, `"replica_id":null`} {
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), want) {
			t.Errorf("status %d, want %s: %s", rec.Code, want, rec.Body)
		}
	}
	if !reflect.DeepEqual(runner.input.Replicas, []deploymententity.ReplicaID{replica}) {
		t.Errorf("replicas = %v", runner.input.Replicas)
	}
	runner.calls = 0
	if rec := post(t, runner, adminPath, `{"replica_ids":[]}`); rec.Code != http.StatusBadRequest || runner.calls != 0 {
		t.Errorf("empty: status %d, %d calls", rec.Code, runner.calls)
	}
}
