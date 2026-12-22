package metricpresetsrest

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/metric"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metricpreset"
)

// captureRunner keeps what the handler gave it and answers one series, or err.
type captureRunner struct {
	scope   metricpreset.Scope
	id      entity.MetricPresetID
	input   metricpreset.ExecuteInput
	preview metricpreset.PreviewInput
	admin   bool
	err     error
	// stamp is the timestamp of the point of the answer; zero means 1.5.
	stamp float64
}

func (c *captureRunner) answer() (metric.Result, error) {
	stamp := 1.5
	if c.stamp != 0 {
		stamp = c.stamp
	}
	return metric.Result{Status: "success", ResultType: "vector", Result: []metric.Series{{
		Metric: []metric.LabelFilter{{Key: "backendai_project_id", Value: "p"}},
		Values: []metric.Point{{Timestamp: stamp, Value: "0.5"}},
	}}}, c.err
}

func (c *captureRunner) ScopedExecute(_ context.Context, id entity.MetricPresetID, scope metricpreset.Scope, in metricpreset.ExecuteInput) (metric.Result, error) {
	c.id, c.scope, c.input = id, scope, in
	return c.answer()
}

func (c *captureRunner) AdminExecute(_ context.Context, id entity.MetricPresetID, in metricpreset.ExecuteInput) (metric.Result, error) {
	c.id, c.input, c.admin = id, in, true
	return c.answer()
}

func (c *captureRunner) AdminPreview(_ context.Context, in metricpreset.PreviewInput) (metric.Result, error) {
	c.preview = in
	return c.answer()
}

func mounted(t *testing.T, run *captureRunner) http.Handler {
	t.Helper()
	mux := http.NewServeMux()
	Mount(mux, "/api", Ops{Runner: run}, validate.New())
	return mux
}

func post(h http.Handler, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// The three runs are served: none answers 404 or 501.
func TestTheRunsAreServed(t *testing.T) {
	run := &captureRunner{}
	h := mounted(t, run)
	id := uuid.Must(uuid.NewV7())
	project := uuid.Must(uuid.NewV7())
	cases := map[string]struct{ path, body string }{
		"scoped":  {"/api/v2/metric-presets/" + id.String() + "/scoped/execute", `{"scope":{"project_id":"` + project.String() + `"},"filter_labels":[{"key":"a","value":"1"}],"group_labels":["b"],"time_window":"10m"}`},
		"admin":   {"/api/v2/metric-presets/" + id.String() + "/execute", `{}`},
		"preview": {"/api/v2/metric-presets/preview", `{"query_template":"up{${{labels}}}"}`},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			rec := post(h, c.path, c.body)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
			}
			var got struct {
				Status     string `json:"status"`
				ResultType string `json:"result_type"`
				Result     []struct {
					Metric []struct{ Key, Value string } `json:"metric"`
					Values []struct {
						Timestamp float64 `json:"timestamp"`
						Value     string  `json:"value"`
					} `json:"values"`
				} `json:"result"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if got.Status != "success" || len(got.Result) != 1 || got.Result[0].Metric[0].Key != "backendai_project_id" || got.Result[0].Values[0].Value != "0.5" {
				t.Errorf("body = %s", rec.Body)
			}
		})
	}
	if run.preview.QueryTemplate != "up{${{labels}}}" {
		t.Errorf("preview = %+v", run.preview)
	}
}

func TestScopedExecuteKeepsTheScopeAndTheInput(t *testing.T) {
	run := &captureRunner{}
	id := uuid.Must(uuid.NewV7())
	project := uuid.Must(uuid.NewV7())
	rec := post(mounted(t, run), "/api/v2/metric-presets/"+id.String()+"/scoped/execute",
		`{"scope":{"project_id":"`+project.String()+`"},"filter_labels":[{"key":"a","value":"1"}],"group_labels":["b"],"time_window":"10m",
		"time_range":{"start":"2026-12-01T00:00:00Z","end":"2026-12-01T01:00:00Z","step":"60s"}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
	if run.id.UUID() != id || run.scope != (metricpreset.Scope{Kind: metricpreset.ScopeProject, ID: project}) {
		t.Errorf("id = %v, scope = %+v", run.id, run.scope)
	}
	in := run.input
	if len(in.FilterLabels) != 1 || in.FilterLabels[0] != (metric.LabelFilter{Key: "a", Value: "1"}) || len(in.GroupLabels) != 1 ||
		in.TimeWindow == nil || *in.TimeWindow != "10m" || in.TimeRange == nil || in.TimeRange.Step != "60s" {
		t.Errorf("input = %+v", in)
	}
}

func TestEveryKindOfScopeIsRead(t *testing.T) {
	id := uuid.Must(uuid.NewV7())
	cases := map[string]metricpreset.ScopeKind{
		"session_id": metricpreset.ScopeSession, "deployment_id": metricpreset.ScopeDeployment, "user_id": metricpreset.ScopeUser,
		"project_id": metricpreset.ScopeProject, "domain_id": metricpreset.ScopeDomain, "agent_id": metricpreset.ScopeAgent,
		"resource_group_id": metricpreset.ScopeResourceGroup,
	}
	for key, kind := range cases {
		run := &captureRunner{}
		rec := post(mounted(t, run), "/api/v2/metric-presets/"+id.String()+"/scoped/execute", `{"scope":{"`+key+`":"`+id.String()+`"}}`)
		if rec.Code != http.StatusOK || run.scope != (metricpreset.Scope{Kind: kind, ID: id}) {
			t.Errorf("%s: status = %d, scope = %+v", key, rec.Code, run.scope)
		}
	}
}

func TestAScopeNeedsExactlyOneId(t *testing.T) {
	id := uuid.Must(uuid.NewV7()).String()
	for name, scope := range map[string]string{"none": `{}`, "two": `{"project_id":"` + id + `","user_id":"` + id + `"}`} {
		rec := post(mounted(t, &captureRunner{}), "/api/v2/metric-presets/"+id+"/scoped/execute", `{"scope":`+scope+`}`)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400", name, rec.Code)
		}
	}
}

func TestARefusalOfTheRunnerIsItsStatus(t *testing.T) {
	id := uuid.Must(uuid.NewV7()).String()
	for _, c := range []struct {
		kind errcode.Kind
		want int
	}{{errcode.Forbidden, 403}, {errcode.InvalidInput, 400}, {errcode.NotFound, 404}, {errcode.Unavailable, 503}, {errcode.BadGateway, 502}} {
		run := &captureRunner{err: errcode.NewEntity(metricpreset.Type(), errcode.Read, c.kind)}
		rec := post(mounted(t, run), "/api/v2/metric-presets/"+id+"/execute", `{}`)
		if rec.Code != c.want {
			t.Errorf("%s: status = %d, want %d", c.kind, rec.Code, c.want)
		}
	}
}

// A Unix timestamp with a fraction keeps the milliseconds in the JSON number.
func TestATimestampKeepsItsPrecision(t *testing.T) {
	run := &captureRunner{}
	id := uuid.Must(uuid.NewV7()).String()
	run.stamp = 1767225600.123
	rec := post(mounted(t, run), "/api/v2/metric-presets/"+id+"/execute", `{}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
	var got struct {
		Result []struct {
			Values []struct {
				Timestamp float64 `json:"timestamp"`
			} `json:"values"`
		} `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if ts := got.Result[0].Values[0].Timestamp; ts != 1767225600.123 {
		t.Errorf("timestamp = %v, want 1767225600.123", ts)
	}
}
