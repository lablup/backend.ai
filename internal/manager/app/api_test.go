package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/frametest"
	framegen "github.com/lablup/backend.ai/internal/api/frametest/graphql/gen"
	frameresolver "github.com/lablup/backend.ai/internal/api/frametest/graphql/resolver"
	framerest "github.com/lablup/backend.ai/internal/api/frametest/rest"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/manager/app"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// frameIDs are the ids of the five test frames, in order.
func frameID(n int) frametest.FrameID {
	return entity.NewID[frametest.FrameKind](uuid.MustParse(fmt.Sprintf("0192a000-0000-7000-8000-00000000000%d", n)))
}

// testAuth is the test authenticator: every request is the same user.
type testAuth struct{}

func (testAuth) Authenticate(*http.Request) (requestctx.ActorUser, error) {
	return requestctx.ActorUser{}, nil
}

// frameAPI returns the /api handler with the frame tag and the frame GraphQL schema
// registered the way routes.go registers a moved entity.
func frameAPI() http.Handler {
	var frames []frametest.Frame
	for n := 1; n <= 5; n++ {
		frames = append(frames, frametest.Frame{ID: frameID(n), Name: fmt.Sprintf("frame-%d", n)})
	}
	return frameAPIWith(frametest.NewMemory(frames...))
}

// frameAPIWith is frameAPI over the given operations.
func frameAPIWith(ops frametest.Ops) http.Handler {
	mounts := []func(mux *http.ServeMux, baseURL string, v *validate.Validator){
		func(mux *http.ServeMux, baseURL string, v *validate.Validator) { framerest.Mount(mux, baseURL, ops, v) },
	}
	es := framegen.NewExecutableSchema(framegen.Config{Resolvers: &frameresolver.Resolver{FrameOps: ops}})
	return app.APIHandler(mounts, es, testAuth{}, validate.New())
}

func serve(h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(context.Background(), method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decode(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("body %q is not JSON: %v", rec.Body.String(), err)
	}
	return out
}

func frameRelayID(n int) string { return compat.EncodeID("Frame", frameID(n)) }

func TestRESTOperationResponds(t *testing.T) {
	t.Parallel()
	h := frameAPI()
	rec := serve(h, http.MethodGet, app.APIPrefix+"/v2/frames/"+frameID(2).String(), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	got := decode(t, rec)
	if got["id"] != frameID(2).String() || got["name"] != "frame-2" {
		t.Fatalf("body = %v", got)
	}
}

func TestRESTSearchPages(t *testing.T) {
	t.Parallel()
	h := frameAPI()
	nodes := func(m map[string]any) []string {
		var names []string
		for _, it := range m["items"].([]any) {
			names = append(names, it.(map[string]any)["name"].(string))
		}
		return names
	}
	search := func(body string) map[string]any {
		t.Helper()
		rec := serve(h, http.MethodPost, app.APIPrefix+"/v2/frames/search", body)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
		}
		return decode(t, rec)
	}

	t.Run("no arguments is limit 10 offset 0", func(t *testing.T) {
		got := search(`{}`)
		if n := len(nodes(got)); n != 5 || got["total_count"] != float64(5) {
			t.Fatalf("result = %v", got)
		}
	})
	t.Run("offset form", func(t *testing.T) {
		got := search(`{"limit":2,"offset":1}`)
		if names := nodes(got); strings.Join(names, ",") != "frame-2,frame-3" || got["total_count"] != float64(5) {
			t.Fatalf("result = %v", got)
		}
	})
	t.Run("offset past the page continues", func(t *testing.T) {
		got := search(`{"limit":2,"offset":3}`)
		if names := nodes(got); strings.Join(names, ",") != "frame-4,frame-5" || got["total_count"] != float64(5) {
			t.Fatalf("result = %v", got)
		}
	})
}

func TestRESTErrorsTakeTheProblemShape(t *testing.T) {
	t.Parallel()
	h := frameAPI()
	tests := []struct {
		name     string
		method   string
		path     string
		body     string
		status   int
		code     string
		wantMsg  bool
		wantType string
	}{
		{"errcode not found", http.MethodGet, "/v2/frames/" + frameID(9).String(), "", 404, "frame_read_not-found", true, ""},
		{"param does not bind", http.MethodGet, "/v2/frames/not-a-uuid", "", 400, "request_parse_bad-request", true, ""},
		{"negative offset", http.MethodPost, "/v2/frames/search", `{"offset":-1}`, 400, "pagination_search_bad-request", true, ""},
		{"body does not decode", http.MethodPost, "/v2/frames/search", `{`, 400, "request_parse_bad-request", true, ""},
		{"error without errcode", http.MethodGet, "/v2/frames/" + frametest.BrokenID().String(), "", 500, "server_handle_internal", false, ""},
		{"unmoved path", http.MethodGet, "/v2/domains", "", 404, "route_dispatch_not-found", true, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := serve(h, tt.method, app.APIPrefix+tt.path, tt.body)
			if rec.Code != tt.status {
				t.Fatalf("status = %d, want %d, body %s", rec.Code, tt.status, rec.Body)
			}
			if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
				t.Fatalf("content type = %q", ct)
			}
			got := decode(t, rec)
			if got["error_code"] != tt.code {
				t.Fatalf("error_code = %v, want %s", got["error_code"], tt.code)
			}
			if want := "https://api.backend.ai/probs/" + tt.code; got["type"] != want {
				t.Fatalf("type = %v, want %s", got["type"], want)
			}
			if got["title"] != http.StatusText(tt.status) {
				t.Fatalf("title = %v", got["title"])
			}
			if _, has := got["msg"]; has != tt.wantMsg {
				t.Fatalf("msg present = %v, want %v (body %v)", has, tt.wantMsg, got)
			}
		})
	}
}

func TestRequestIDHeader(t *testing.T) {
	t.Parallel()
	h := frameAPI()
	rec := serve(h, http.MethodGet, app.APIPrefix+"/v2/frames/"+frameID(1).String(), "")
	if rec.Header().Get("X-Request-Id") == "" {
		t.Fatal("the response has no request id")
	}
}

func gql(t *testing.T, h http.Handler, q string) map[string]any {
	t.Helper()
	body, err := json.Marshal(map[string]string{"query": q})
	if err != nil {
		t.Fatal(err)
	}
	rec := serve(h, http.MethodPost, app.APIPrefix+"/admin/gql", string(body))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	return decode(t, rec)
}

func TestGraphQLOperationResponds(t *testing.T) {
	t.Parallel()
	h := frameAPI()
	got := gql(t, h, fmt.Sprintf(`{ frame(id: %q) { id name } }`, frameRelayID(3)))
	frame := got["data"].(map[string]any)["frame"].(map[string]any)
	if frame["id"] != frameRelayID(3) || frame["name"] != "frame-3" {
		t.Fatalf("response = %v", got)
	}

	page := gql(t, h, `{ frames(limit: 2) { totalCount items { name } } }`)
	frames := page["data"].(map[string]any)["frames"].(map[string]any)
	nodes := frames["items"].([]any)
	if frames["totalCount"] != float64(5) || len(nodes) != 2 {
		t.Fatalf("response = %v", page)
	}
	if name := nodes[1].(map[string]any)["name"]; name != "frame-2" {
		t.Fatalf("second node = %v", nodes[1])
	}
}

func TestGraphQLNode(t *testing.T) {
	t.Parallel()
	h := frameAPI()
	got := gql(t, h, fmt.Sprintf(`{ node(id: %q) { id ... on Frame { name } } }`, frameRelayID(4)))
	node := got["data"].(map[string]any)["node"].(map[string]any)
	if node["id"] != frameRelayID(4) || node["name"] != "frame-4" {
		t.Fatalf("response = %v", got)
	}
	other := gql(t, h, fmt.Sprintf(`{ node(id: %q) { id } }`, compat.EncodeRelayID("Other", frameID(1).UUID())))
	if other["data"].(map[string]any)["node"] != nil {
		t.Fatalf("a node of an unknown type must be null: %v", other)
	}
}

func TestGraphQLErrorsTakeTheErrorShape(t *testing.T) {
	t.Parallel()
	h := frameAPI()
	tests := []struct {
		name string
		q    string
		code string
		msg  string
	}{
		{"errcode not found", fmt.Sprintf(`{ frame(id: %q) { id } }`, frameRelayID(9)), "frame_read_not-found", "no such frame"},
		{"relay id does not decode", `{ frame(id: "!!!") { id } }`, "relay_read_bad-request", ""},
		{"relay id of another type", fmt.Sprintf(`{ frame(id: %q) { id } }`, compat.EncodeRelayID("Other", frameID(1).UUID())), "relay_read_bad-request", ""},
		{"negative offset", `{ frames(offset: -1) { totalCount } }`, "pagination_search_bad-request", ""},
		{"error without errcode", fmt.Sprintf(`{ frame(id: %q) { id } }`, compat.EncodeID("Frame", frametest.BrokenID())), "server_handle_internal", "Internal Server Error"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := gql(t, h, tt.q)
			errs, _ := got["errors"].([]any)
			if len(errs) != 1 {
				t.Fatalf("errors = %v", got["errors"])
			}
			e := errs[0].(map[string]any)
			if code := e["extensions"].(map[string]any)["code"]; code != tt.code {
				t.Fatalf("extensions.code = %v, want %s", code, tt.code)
			}
			if tt.msg != "" && e["message"] != tt.msg {
				t.Fatalf("message = %v, want %q", e["message"], tt.msg)
			}
			if tt.code == "server_handle_internal" && strings.Contains(fmt.Sprint(e["message"]), "down") {
				t.Fatalf("a 5xx message must not show the cause: %v", e["message"])
			}
		})
	}
}

func TestServerServesTheFrame(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	c, err := app.Options{
		ListenAddr:    "127.0.0.1:0",
		Postgres:      db.Options{URL: databaseURL(t)},
		Authenticator: testAuth{},
	}.Complete()
	if err != nil {
		t.Fatal(err)
	}
	s, err := app.New(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Stop(context.WithoutCancel(ctx)) })
	if err := s.Start(ctx); err != nil {
		t.Fatal(err)
	}

	t.Run("graphql endpoint answers", func(t *testing.T) {
		got := gql(t, s.Handler(), `{ __schema { queryType { name } } }`)
		name := got["data"].(map[string]any)["__schema"].(map[string]any)["queryType"].(map[string]any)["name"]
		if name != "Query" {
			t.Fatalf("response = %v", got)
		}
	})
	t.Run("node finds no node before an entity moves", func(t *testing.T) {
		got := gql(t, s.Handler(), fmt.Sprintf(`{ node(id: %q) { id } }`, frameRelayID(1)))
		if got["data"].(map[string]any)["node"] != nil {
			t.Fatalf("response = %v", got)
		}
	})
	for _, path := range []string{"/api/v2/frames/" + frameID(1).String(), "/v2/domains", "/"} {
		t.Run("unmoved path "+path, func(t *testing.T) {
			if rec := serve(s.Handler(), http.MethodGet, path, ""); rec.Code != http.StatusNotFound {
				t.Fatalf("status = %d, want 404", rec.Code)
			}
		})
	}
}

func TestNoAuthenticatorRejectsAPI(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, err := app.New(ctx, completedAt(t, databaseURL(t)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Stop(context.WithoutCancel(ctx)) })
	if err := s.Start(ctx); err != nil {
		t.Fatal(err)
	}

	for _, tt := range []struct{ method, path, body string }{
		{http.MethodPost, app.APIPrefix + "/admin/gql", `{"query":"{ __typename }"}`},
		{http.MethodPost, app.APIPrefix + "/v2/domains", `{"name":"x"}`},
	} {
		rec := serve(s.Handler(), tt.method, tt.path, tt.body)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s %s: status = %d, want 401", tt.method, tt.path, rec.Code)
		}
		if got := decode(t, rec)["error_code"]; got != "auth_authenticate_unauthorized" {
			t.Fatalf("error_code = %v", got)
		}
	}
}
