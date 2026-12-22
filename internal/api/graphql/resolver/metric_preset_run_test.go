package resolver

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/metric"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metricpreset"
)

// recordingRunner keeps what the resolvers gave it and answers one series, or err.
type recordingRunner struct {
	scope   metricpreset.Scope
	id      entity.MetricPresetID
	input   metricpreset.ExecuteInput
	preview metricpreset.PreviewInput
	admin   bool
	err     error
}

func (c *recordingRunner) answer() (metric.Result, error) {
	return metric.Result{Status: "success", ResultType: "matrix", Result: []metric.Series{{
		Metric: []metric.LabelFilter{{Key: "backendai_project_id", Value: "p"}},
		Values: []metric.Point{{Timestamp: 1.5, Value: "0.5"}},
	}}}, c.err
}

func (c *recordingRunner) ScopedExecute(_ context.Context, id entity.MetricPresetID, scope metricpreset.Scope, in metricpreset.ExecuteInput) (metric.Result, error) {
	c.id, c.scope, c.input = id, scope, in
	return c.answer()
}

func (c *recordingRunner) AdminExecute(_ context.Context, id entity.MetricPresetID, in metricpreset.ExecuteInput) (metric.Result, error) {
	c.id, c.input, c.admin = id, in, true
	return c.answer()
}

func (c *recordingRunner) AdminPreview(_ context.Context, in metricpreset.PreviewInput) (metric.Result, error) {
	c.preview = in
	return c.answer()
}

func metricPresetQuery(t *testing.T, run *recordingRunner, query string, vars map[string]any) map[string]any {
	t.Helper()
	res := &Resolver{MetricPresetRunner: run}
	h := NewHandler(gen.NewExecutableSchema(gen.Config{Resolvers: res}), validate.New(), res)
	body, err := json.Marshal(map[string]any{"query": query, "variables": vars})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/graphql", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("body = %s: %v", rec.Body, err)
	}
	return out
}

func noErrors(t *testing.T, out map[string]any) {
	t.Helper()
	if errs, ok := out["errors"]; ok {
		t.Fatalf("errors = %v", errs)
	}
}

const resultFields = `status resultType result { metric { key value } values { timestamp value } }`

// The fields of the runs are served: none answers "not implemented".
func TestTheRunsAreServed(t *testing.T) {
	id, project := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	run := &recordingRunner{}
	out := metricPresetQuery(t, run, `query($id: UUID!, $scope: MetricPresetScope!) {
		scopedMetricPresetResult(id: $id, scope: $scope, input: {
			filterLabels: [{key: "a", value: "1"}], groupLabels: ["b"], timeWindow: "10m",
			timeRange: {start: "2026-12-01T00:00:00Z", end: "2026-12-01T01:00:00Z", step: "60s"}
		}) { `+resultFields+` } }`,
		map[string]any{"id": id.String(), "scope": map[string]any{"projectId": project.String()}})
	noErrors(t, out)
	got := out["data"].(map[string]any)["scopedMetricPresetResult"].(map[string]any)
	if got["status"] != "success" || got["resultType"] != "matrix" || len(got["result"].([]any)) != 1 {
		t.Errorf("result = %v", got)
	}
	if run.id.UUID() != id || run.scope != (metricpreset.Scope{Kind: metricpreset.ScopeProject, ID: project}) {
		t.Errorf("id = %v, scope = %+v", run.id, run.scope)
	}
	in := run.input
	if len(in.FilterLabels) != 1 || len(in.GroupLabels) != 1 || in.TimeWindow == nil || *in.TimeWindow != "10m" || in.TimeRange == nil || in.TimeRange.Step != "60s" {
		t.Errorf("input = %+v", in)
	}

	run = &recordingRunner{}
	noErrors(t, metricPresetQuery(t, run, `query($id: UUID!) { adminMetricPresetResult(id: $id) { `+resultFields+` } }`, map[string]any{"id": id.String()}))
	if !run.admin || run.id.UUID() != id {
		t.Errorf("admin = %v, id = %v", run.admin, run.id)
	}

	run = &recordingRunner{}
	noErrors(t, metricPresetQuery(t, run, `query { adminMetricPresetPreview(input: {queryTemplate: "up{${{labels}}}", groupLabels: ["a"]}) { `+resultFields+` } }`, nil))
	if run.preview.QueryTemplate != "up{${{labels}}}" || len(run.preview.Run.GroupLabels) != 1 {
		t.Errorf("preview = %+v", run.preview)
	}
}

func TestEveryKindOfScopeIsRead(t *testing.T) {
	id := uuid.Must(uuid.NewV7())
	cases := map[string]metricpreset.ScopeKind{
		"sessionId": metricpreset.ScopeSession, "deploymentId": metricpreset.ScopeDeployment, "userId": metricpreset.ScopeUser,
		"projectId": metricpreset.ScopeProject, "domainId": metricpreset.ScopeDomain, "agentId": metricpreset.ScopeAgent,
		"resourceGroupId": metricpreset.ScopeResourceGroup,
	}
	for key, kind := range cases {
		run := &recordingRunner{}
		out := metricPresetQuery(t, run, `query($id: UUID!, $scope: MetricPresetScope!) {
			scopedMetricPresetResult(id: $id, scope: $scope) { status } }`, map[string]any{"id": id.String(), "scope": map[string]any{key: id.String()}})
		noErrors(t, out)
		if run.scope != (metricpreset.Scope{Kind: kind, ID: id}) {
			t.Errorf("%s: scope = %+v", key, run.scope)
		}
	}
}

func TestAScopeNeedsExactlyOneId(t *testing.T) {
	id := uuid.Must(uuid.NewV7()).String()
	for name, scope := range map[string]map[string]any{"none": {}, "two": {"projectId": id, "userId": id}} {
		out := metricPresetQuery(t, &recordingRunner{}, `query($id: UUID!, $scope: MetricPresetScope!) {
			scopedMetricPresetResult(id: $id, scope: $scope) { status } }`, map[string]any{"id": id, "scope": scope})
		if _, ok := out["errors"]; !ok {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestARefusalOfTheRunnerIsItsCode(t *testing.T) {
	id := uuid.Must(uuid.NewV7()).String()
	run := &recordingRunner{err: errcode.NewEntity(metricpreset.Type(), errcode.Read, errcode.Forbidden)}
	out := metricPresetQuery(t, run, `query($id: UUID!) { adminMetricPresetResult(id: $id) { status } }`, map[string]any{"id": id})
	errs, ok := out["errors"].([]any)
	if !ok || len(errs) != 1 {
		t.Fatalf("errors = %v", out["errors"])
	}
	code := errs[0].(map[string]any)["extensions"].(map[string]any)["code"]
	if code != "metric-preset_read_forbidden" {
		t.Errorf("code = %v", code)
	}
}
