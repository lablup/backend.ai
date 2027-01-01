package app_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	agentmetricsrest "github.com/lablup/backend.ai/internal/api/rest/agentmetrics"
	sessionmetricsrest "github.com/lablup/backend.ai/internal/api/rest/sessionmetrics"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/agentmetric"
	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/entity"
	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
	"github.com/lablup/backend.ai/internal/domain/metric"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/sessionmetric"
	"github.com/lablup/backend.ai/internal/manager/app"
	metricqueryservice "github.com/lablup/backend.ai/internal/service/metricquery"
)

type metricUser struct{}

func (metricUser) Authenticate(*http.Request) (requestctx.ActorUser, error) {
	return requestctx.ActorUser{ID: entity.NewID[entity.UserKind](uuid.MustParse("0192a000-0000-7000-8000-000000000001")), Role: rbac.User}, nil
}

// metricRecorder is the store and the metric store of the session metric service.
type metricRecorder struct {
	queries []metric.Query
	// conns are the connections of the queries and lists.
	conns []datasource.Connection
	// refuse is what AuthorizeAgents answers.
	refuse error
}

// metricSource is the data source the fake store answers.
func metricSource() datasource.Source {
	return datasource.Source{Connection: datasource.Connection{
		ID:     entity.NewID[datasourceentity.Kind](uuid.MustParse("0192a000-0000-7000-8000-0000000000c1")),
		Secret: json.RawMessage(`{"token":"t"}`),
	}}
}

// wantConns checks that every query and list got the connection of metricSource.
func (m *metricRecorder) wantConns(t *testing.T) {
	t.Helper()
	want := metricSource().Connection
	if len(m.conns) == 0 {
		t.Fatal("no query reached the metric store")
	}
	for _, got := range m.conns {
		if got.ID != want.ID || string(got.Secret) != string(want.Secret) {
			t.Fatalf("got %s with secret of %d bytes", got, len(got.Secret))
		}
	}
}

func (*metricRecorder) AuthorizeSessions(context.Context, sessionmetric.Request) (datasource.Decided[sessionmetric.Grant], error) {
	return datasource.Decided[sessionmetric.Grant]{Source: metricSource()}, nil
}

func (m *metricRecorder) Query(_ context.Context, conn datasource.Connection, q metric.Query) (metric.Result, error) {
	m.conns = append(m.conns, conn)
	m.queries = append(m.queries, q)
	return metric.Result{Status: "success", ResultType: "vector", Result: []metric.Series{{
		Metric: []metric.LabelFilter{{Key: "a", Value: "b"}},
		Values: []metric.Point{{Timestamp: 1, Value: "2"}},
	}}}, nil
}

func (m *metricRecorder) LabelValues(_ context.Context, conn datasource.Connection, _ metric.ValuesQuery) ([]string, error) {
	m.conns = append(m.conns, conn)
	return []string{"gpu0"}, nil
}

func (m *metricRecorder) AuthorizeAgents(context.Context, agentmetric.Request) (datasource.Decided[agentmetric.Grant], error) {
	return datasource.Decided[agentmetric.Grant]{Source: metricSource()}, m.refuse
}

// A project scoped query of both APIs reaches the metric store with the project condition.
func TestSessionMetricAPIsSendTheScopeCondition(t *testing.T) {
	t.Parallel()
	rec := &metricRecorder{}
	engine, err := metricqueryservice.NewEngine(metricqueryservice.EngineDeps{Metrics: rec}, metricqueryservice.Options{})
	if err != nil {
		t.Fatal(err)
	}
	svc, err := metricqueryservice.NewSessions(engine, rec)
	if err != nil {
		t.Fatal(err)
	}
	root := &resolver.Resolver{}
	root.UseSessionMetrics(svc)
	mounts := []func(mux *http.ServeMux, baseURL string, v *validate.Validator){
		func(mux *http.ServeMux, baseURL string, v *validate.Validator) {
			sessionmetricsrest.Mount(mux, baseURL, svc, v)
		},
	}
	h := app.APIHandler(mounts, gen.NewExecutableSchema(gen.Config{Resolvers: root}), metricUser{}, validate.New())
	project := uuid.MustParse("0192a000-0000-7000-8000-0000000000aa")
	want := `backendai_project_id="` + project.String() + `"`
	const gql = `{"query":"query($p: UUID!) { scopedSessionMetric(scope: {projectId: $p}, input: {query: \"up\"}) { status result { metric { key value } values { timestamp value } } } }","variables":{"p":"%s"}}`
	requests := []struct{ path, body string }{
		{"/v2/session-metrics/scoped/query", `{"scope":{"project_id":"` + project.String() + `"},"query":"up"}`},
		{"/admin/gql", strings.Replace(gql, "%s", project.String(), 1)},
	}
	for i, r := range requests {
		got := serve(h, http.MethodPost, app.APIPrefix+r.path, r.body)
		if got.Code != http.StatusOK || strings.Contains(got.Body.String(), `"errors"`) || !strings.Contains(got.Body.String(), `"success"`) {
			t.Fatalf("%s: %d %s", r.path, got.Code, got.Body)
		}
		if len(rec.queries) != i+1 || !strings.Contains(rec.queries[i].Expr, want) {
			t.Fatalf("%s: queries = %+v", r.path, rec.queries)
		}
	}
	rec.wantConns(t)
	refused := serve(h, http.MethodPost, app.APIPrefix+"/v2/session-metrics/scoped/query",
		`{"scope":{"project_id":"`+project.String()+`"},"query":"up{backendai_project_id=\"x\"}"}`)
	if refused.Code != http.StatusBadRequest || len(rec.queries) != len(requests) {
		t.Fatalf("refused: %d %s", refused.Code, refused.Body)
	}
}

// Both APIs send the node conditions, list names and label values, and answer the refusal of the
// store.
func TestAgentMetricAPIs(t *testing.T) {
	t.Parallel()
	rec := &metricRecorder{}
	engine, err := metricqueryservice.NewEngine(metricqueryservice.EngineDeps{Metrics: rec}, metricqueryservice.Options{})
	if err != nil {
		t.Fatal(err)
	}
	sessions, err := metricqueryservice.NewSessions(engine, rec)
	if err != nil {
		t.Fatal(err)
	}
	agents, err := metricqueryservice.NewAgents(engine, rec)
	if err != nil {
		t.Fatal(err)
	}
	root := &resolver.Resolver{}
	root.UseSessionMetrics(sessions)
	root.UseAgentMetrics(agents)
	mounts := []func(mux *http.ServeMux, baseURL string, v *validate.Validator){
		func(mux *http.ServeMux, baseURL string, v *validate.Validator) {
			sessionmetricsrest.Mount(mux, baseURL, sessions, v)
			agentmetricsrest.Mount(mux, baseURL, agents, v)
		},
	}
	h := app.APIHandler(mounts, gen.NewExecutableSchema(gen.Config{Resolvers: root}), metricUser{}, validate.New())
	id := "0192a000-0000-7000-8000-0000000000aa"
	graphql := func(query string) string {
		return `{"query":"` + strings.ReplaceAll(query, `"`, `\"`) + `"}`
	}
	requests := []struct{ path, body, want string }{
		{"/v2/agent-metrics/scoped/query", `{"scope":{"agent_id":"` + id + `"},"query":"up"}`, `"success"`},
		{"/v2/agent-metrics/query", `{"query":"up"}`, `"success"`},
		{"/v2/agent-metrics/scoped/names", `{"scope":{"resource_group_id":"` + id + `"}}`, `"names":["gpu0"]`},
		{"/v2/agent-metrics/label-values", `{"label":"gpu"}`, `"values":["gpu0"]`},
		{"/v2/session-metrics/scoped/label-values", `{"scope":{"project_id":"` + id + `"},"label":"value_type"}`, `"values":["gpu0"]`},
		{"/v2/session-metrics/names", `{}`, `"names":["gpu0"]`},
		{"/admin/gql", graphql(`{ scopedAgentMetric(scope: {agentId: "` + id + `"}, input: {query: "up"}) { status } }`), `"success"`},
		{"/admin/gql", graphql(`{ adminAgentMetricNames(input: {}) }`), `["gpu0"]`},
		{"/admin/gql", graphql(`{ scopedSessionMetricLabelValues(scope: {projectId: "` + id + `"}, input: {label: "value_type"}) }`), `["gpu0"]`},
	}
	for _, r := range requests {
		got := serve(h, http.MethodPost, app.APIPrefix+r.path, r.body)
		if got.Code != http.StatusOK || strings.Contains(got.Body.String(), `"errors"`) || !strings.Contains(got.Body.String(), r.want) {
			t.Fatalf("%s %s: %d %s", r.path, r.body, got.Code, got.Body)
		}
	}
	rec.wantConns(t)
	for _, q := range rec.queries {
		if !strings.Contains(q.Expr, `backendai_session_id=""`) || !strings.Contains(q.Expr, `backendai_project_id=""`) {
			t.Errorf("query = %s", q.Expr)
		}
	}

	rec.refuse = agentmetric.Forbidden()
	refused := serve(h, http.MethodPost, app.APIPrefix+"/v2/agent-metrics/scoped/query", requests[0].body)
	if refused.Code != http.StatusForbidden {
		t.Errorf("REST refusal: %d %s", refused.Code, refused.Body)
	}
	refused = serve(h, http.MethodPost, app.APIPrefix+"/admin/gql", requests[6].body)
	if !strings.Contains(refused.Body.String(), "agent_read_forbidden") && !strings.Contains(refused.Body.String(), "forbidden") {
		t.Errorf("GraphQL refusal: %d %s", refused.Code, refused.Body)
	}
}
