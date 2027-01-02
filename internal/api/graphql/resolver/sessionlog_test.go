package resolver_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	deploymententity "github.com/lablup/backend.ai/internal/domain/entity/deployment"
	"github.com/lablup/backend.ai/internal/domain/logquery"
	"github.com/lablup/backend.ai/internal/domain/sessionlog"
)

const (
	sessionLogSession = "0192f4a0-0000-7000-8000-00000000aaaa"
	sessionLogKernel  = "0192f4a0-0000-7000-8000-00000000bbbb"
)

// sessionLogFake keeps what the resolver passes. It checks the cursor as the service does.
type sessionLogFake struct {
	result sessionlog.Result
	err    error
	calls  int
	scope  sessionlog.Scope
	input  sessionlog.Input
}

func (f *sessionLogFake) ScopedQuery(_ context.Context, scope sessionlog.Scope, in sessionlog.Input) (sessionlog.Result, error) {
	f.calls++
	f.scope, f.input = scope, in
	if _, err := sessionlog.DecodeCursor(scope, in); err != nil {
		return sessionlog.Result{}, err
	}
	return f.result, f.err
}

func (f *sessionLogFake) AdminQuery(ctx context.Context, in sessionlog.Input) (sessionlog.Result, error) {
	return f.ScopedQuery(ctx, sessionlog.Scope{Kind: sessionlog.ScopeGlobal}, in)
}

func postSessionLog(t *testing.T, ops *sessionLogFake, query string, variables map[string]any) response {
	t.Helper()
	r := &resolver.Resolver{}
	r.UseSessionLogs(ops)
	h := resolver.NewHandler(gen.NewExecutableSchema(gen.Config{Resolvers: r}), validate.New(), nil)
	body, err := json.Marshal(map[string]any{"query": query, "variables": variables})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/admin/gql", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out response
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("body %q: %v", rec.Body, err)
	}
	return out
}

func errorCode(t *testing.T, res response) string {
	t.Helper()
	if len(res.Errors) != 1 {
		t.Fatalf("errors = %+v", res.Errors)
	}
	code, _ := res.Errors[0].Extensions["code"].(string)
	return code
}

func TestSessionLogConnectionConvertsTheArgumentsAndTheLines(t *testing.T) {
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	session := entity.NewID[entity.SessionKind](uuid.MustParse(sessionLogSession))
	kernel := entity.NewFieldID[entity.KernelKind](uuid.MustParse(sessionLogKernel))
	ops := &sessionLogFake{result: sessionlog.Result{HasNextPage: true, Lines: []sessionlog.Line{
		{Time: &at, SessionID: session, KernelID: kernel, Stream: logquery.StreamStderr, Body: "a", Cursor: "c1"},
		{SessionID: session, KernelID: kernel, Body: "b", Cursor: "c2"},
	}}}
	res := postSessionLog(t, ops, `query($since: DateTime, $until: DateTime, $kernelIds: [UUID!], $stream: SessionLogStream, $contains: String) {
		scopedSessionLogConnection(scope: {sessionId: "`+sessionLogSession+`"}, since: $since, until: $until, kernelIds: $kernelIds,
			stream: $stream, contains: $contains, order: NEWEST_FIRST, first: 2) {
			edges { cursor node { time sessionId kernelId stream body } }
			pageInfo { hasNextPage hasPreviousPage startCursor endCursor } } }`,
		map[string]any{
			"since": "2026-12-01T00:00:00Z", "until": "2026-12-02T00:00:00Z",
			"kernelIds": []string{sessionLogKernel}, "stream": "STDOUT", "contains": "err",
		})
	if len(res.Errors) > 0 {
		t.Fatalf("errors = %+v", res.Errors)
	}
	limit, until := 2, at.Add(24*time.Hour)
	want := sessionlog.Input{Order: logquery.NewestFirst, Limit: &limit, Filter: logquery.Filter{
		Since: &at, Until: &until, Kernels: []entity.KernelID{kernel}, Stream: logquery.StreamStdout, Contains: "err",
	}}
	if !reflect.DeepEqual(ops.input, want) {
		t.Errorf("input = %+v", ops.input)
	}
	if ops.scope != (sessionlog.Scope{Kind: sessionlog.ScopeSession, ID: uuid.MustParse(sessionLogSession)}) {
		t.Errorf("scope = %+v", ops.scope)
	}
	ids := `"sessionId":"` + sessionLogSession + `","kernelId":"` + sessionLogKernel + `"`
	wantData := `{"edges":[{"cursor":"c1","node":{"time":"2026-12-01T00:00:00Z",` + ids + `,"stream":"STDERR","body":"a"}},` +
		`{"cursor":"c2","node":{"time":null,` + ids + `,"stream":null,"body":"b"}}],` +
		`"pageInfo":{"hasNextPage":true,"hasPreviousPage":false,"startCursor":"c1","endCursor":"c2"}}`
	if got := string(res.Data["scopedSessionLogConnection"]); got != wantData {
		t.Errorf("data = %s", got)
	}
}

func TestSessionLogConnectionAnswersNullForALineWithNoCursor(t *testing.T) {
	ops := &sessionLogFake{result: sessionlog.Result{Lines: []sessionlog.Line{{Body: "a"}}}}
	res := postSessionLog(t, ops, `query { adminSessionLogConnection { edges { cursor } pageInfo { startCursor endCursor } } }`, nil)
	const want = `{"edges":[{"cursor":null}],"pageInfo":{"startCursor":null,"endCursor":null}}`
	if got := string(res.Data["adminSessionLogConnection"]); len(res.Errors) > 0 || got != want {
		t.Errorf("errors = %+v, data = %s", res.Errors, got)
	}
}

func TestSessionLogConnectionAnswersNullIDsForAReplicaWithoutASession(t *testing.T) {
	ops := &sessionLogFake{result: sessionlog.Result{Lines: []sessionlog.Line{{Body: "a"}}}}
	res := postSessionLog(t, ops, `{ scopedSessionLogConnection(scope: {sessionId: "`+sessionLogSession+`"}, first: 1) {
		edges { node { sessionId kernelId } } } }`, nil)
	if len(res.Errors) > 0 {
		t.Fatalf("errors = %+v", res.Errors)
	}
	want := `{"edges":[{"node":{"sessionId":null,"kernelId":null}}]}`
	if got := string(res.Data["scopedSessionLogConnection"]); got != want {
		t.Errorf("data = %s", got)
	}
}

func TestSessionLogConnectionLeavesTheDefaultsToTheService(t *testing.T) {
	ops := &sessionLogFake{}
	res := postSessionLog(t, ops, `query { adminSessionLogConnection { edges { cursor } } }`, nil)
	if len(res.Errors) > 0 {
		t.Fatalf("errors = %+v", res.Errors)
	}
	if ops.scope.Kind != sessionlog.ScopeGlobal || !reflect.DeepEqual(ops.input, sessionlog.Input{}) {
		t.Errorf("scope = %+v, input = %+v", ops.scope, ops.input)
	}
}

func TestSessionLogConnectionRejectsAScopeOfTwoEntities(t *testing.T) {
	const query = `query($scope: SessionLogScope!) { scopedSessionLogConnection(scope: $scope) { edges { cursor } } }`
	ops := &sessionLogFake{}
	res := postSessionLog(t, ops, query, map[string]any{"scope": map[string]any{"sessionId": sessionLogSession, "userId": sessionLogKernel}})
	if code := errorCode(t, res); code != "request_validate_bad-request" || ops.calls != 0 {
		t.Errorf("code = %q, calls = %d", code, ops.calls)
	}
}

func TestSessionLogConnectionPassesTheCursorOn(t *testing.T) {
	scope := sessionlog.Scope{Kind: sessionlog.ScopeProject, ID: uuid.MustParse(sessionLogSession)}
	cursor, err := sessionlog.EncodeCursor(scope, sessionlog.Input{}, sessionlog.CursorState{})
	if err != nil {
		t.Fatal(err)
	}
	const query = `query($after: String, $contains: String) {
		scopedSessionLogConnection(scope: {projectId: "` + sessionLogSession + `"}, contains: $contains, after: $after) { edges { cursor } } }`

	ops := &sessionLogFake{}
	res := postSessionLog(t, ops, query, map[string]any{"after": cursor})
	if len(res.Errors) > 0 || ops.input.Cursor != cursor {
		t.Fatalf("errors = %+v, cursor = %q", res.Errors, ops.input.Cursor)
	}

	res = postSessionLog(t, ops, query, map[string]any{"after": cursor, "contains": "other"})
	if code := errorCode(t, res); code != "session-log_read_bad-request" {
		t.Errorf("code = %q", code)
	}
}

func TestSessionLogConnectionAnswersTheErrorOfNoStore(t *testing.T) {
	ops := &sessionLogFake{err: logquery.NoStore(errors.New("none"))}
	res := postSessionLog(t, ops, `query { adminSessionLogConnection { edges { cursor } } }`, nil)
	if code := errorCode(t, res); code != "log-store_read_unavailable" {
		t.Errorf("code = %q", code)
	}
}

func TestSessionLogConnectionConvertsTheReplicas(t *testing.T) {
	replica := entity.NewID[deploymententity.ReplicaKind](uuid.MustParse(sessionLogKernel))
	ops := &sessionLogFake{result: sessionlog.Result{Lines: []sessionlog.Line{{Body: "a", ReplicaID: replica}, {Body: "b"}}}}
	res := postSessionLog(t, ops, `query($ids: [UUID!]) { adminSessionLogConnection(replicaIds: $ids) { edges { node { replicaId } } } }`,
		map[string]any{"ids": []string{sessionLogKernel}})
	want := `{"edges":[{"node":{"replicaId":"` + sessionLogKernel + `"}},{"node":{"replicaId":null}}]}`
	if got := string(res.Data["adminSessionLogConnection"]); len(res.Errors) > 0 || got != want {
		t.Fatalf("errors = %+v, data = %s", res.Errors, got)
	}
	if !reflect.DeepEqual(ops.input.Replicas, []deploymententity.ReplicaID{replica}) {
		t.Errorf("replicas = %v", ops.input.Replicas)
	}
	ops.calls = 0
	res = postSessionLog(t, ops, `{ adminSessionLogConnection(replicaIds: []) { edges { cursor } } }`, nil)
	if code := errorCode(t, res); code != "request_validate_bad-request" || ops.calls != 0 {
		t.Errorf("code = %q, calls = %d", code, ops.calls)
	}
}
