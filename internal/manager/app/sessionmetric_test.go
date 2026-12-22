package app_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	sessionmetricsrest "github.com/lablup/backend.ai/internal/api/rest/sessionmetrics"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/entity"
	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
	"github.com/lablup/backend.ai/internal/domain/metric"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/sessionmetric"
	"github.com/lablup/backend.ai/internal/manager/app"
	sessionmetricservice "github.com/lablup/backend.ai/internal/service/sessionmetric"
)

type metricUser struct{}

func (metricUser) Authenticate(*http.Request) (requestctx.ActorUser, error) {
	return requestctx.ActorUser{ID: entity.NewID[entity.UserKind](uuid.MustParse("0192a000-0000-7000-8000-000000000001")), Role: rbac.User}, nil
}

// metricRecorder is the store and the metric store of the session metric service.
type metricRecorder struct{ queries []metric.Query }

func (*metricRecorder) Authorize(context.Context, sessionmetric.Request) (sessionmetric.Grant, error) {
	return sessionmetric.Grant{}, nil
}

func (*metricRecorder) Connection(context.Context, datasourceentity.DataSourceID) (datasource.Connection, bool, error) {
	return datasource.Connection{}, true, nil
}

func (m *metricRecorder) Query(_ context.Context, _ datasource.Connection, q metric.Query) (metric.Result, error) {
	m.queries = append(m.queries, q)
	return metric.Result{Status: "success", ResultType: "vector", Result: []metric.Series{{
		Metric: []metric.LabelFilter{{Key: "a", Value: "b"}},
		Values: []metric.Point{{Timestamp: 1, Value: "2"}},
	}}}, nil
}

// A project scoped query of both APIs reaches the metric store with the project condition.
func TestSessionMetricAPIsSendTheScopeCondition(t *testing.T) {
	rec := &metricRecorder{}
	svc, err := sessionmetricservice.New(sessionmetricservice.Deps{Store: rec, Sources: rec, Metrics: rec}, sessionmetricservice.Options{})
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
	refused := serve(h, http.MethodPost, app.APIPrefix+"/v2/session-metrics/scoped/query",
		`{"scope":{"project_id":"`+project.String()+`"},"query":"up{backendai_project_id=\"x\"}"}`)
	if refused.Code != http.StatusBadRequest || len(rec.queries) != len(requests) {
		t.Fatalf("refused: %d %s", refused.Code, refused.Body)
	}
}
