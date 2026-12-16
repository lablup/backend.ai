package metricpresetservice_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metricpreset"
	metricpresetservice "github.com/lablup/backend.ai/internal/service/metricpreset"
	"github.com/lablup/backend.ai/internal/service/metricpreset/metricpresettest"
)

func sessionPreset() metricpreset.MetricPreset {
	target := metricpreset.TargetSession
	return metricpreset.MetricPreset{QueryTemplate: `avg(utilization{${{labels}}})`, TargetType: &target}
}

func series(values ...string) metricpreset.Result {
	var out metricpreset.Result
	for _, v := range values {
		out.Result = append(out.Result, metricpreset.Series{Values: []metricpreset.Point{{Value: v}}})
	}
	return out
}

func newDeploymentMetrics(t *testing.T, store metricpresetservice.MetricStore) *metricpresetservice.DeploymentMetrics {
	t.Helper()
	m, err := metricpresetservice.NewDeploymentMetrics(store, metricpresetservice.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func newDeploymentID() entity.DeploymentID {
	return entity.NewID[entity.DeploymentKind](uuid.Must(uuid.NewV7()))
}

func TestDeploymentMetricsQueriesTheDeploymentAndReturnsTheFirstValue(t *testing.T) {
	store := &metricpresettest.Fake{Result: series("42.5", "7")}
	id := newDeploymentID()
	got := newDeploymentMetrics(t, store).Value(t.Context(), sessionPreset(), id)
	if got.Failure != nil || !got.Found || got.Value != 42.5 {
		t.Fatalf("Value = %+v; want 42.5 found", got)
	}
	calls := store.Calls()
	if len(calls) != 1 || !strings.Contains(calls[0].Expr, `backendai_deployment_id="`+id.UUID().String()+`"`) {
		t.Fatalf("the query does not select the deployment: %+v", calls)
	}
}

func TestDeploymentMetricsHasNoValueForAnEmptyOrNotFiniteAnswer(t *testing.T) {
	for name, res := range map[string]metricpreset.Result{
		"no series": {},
		"no point":  {Result: []metricpreset.Series{{}}},
		"NaN":       series("NaN"),
		"infinite":  series("+Inf"),
	} {
		t.Run(name, func(t *testing.T) {
			got := newDeploymentMetrics(t, &metricpresettest.Fake{Result: res}).Value(t.Context(), sessionPreset(), newDeploymentID())
			if got.Failure != nil || got.Found {
				t.Fatalf("Value = %+v; want no value and no failure", got)
			}
		})
	}
}

func TestDeploymentMetricsFailsForAStoreFailureAndAPresetItCannotRun(t *testing.T) {
	id := newDeploymentID()
	if got := newDeploymentMetrics(t, &metricpresettest.Fake{Err: errors.New("down")}).Value(t.Context(), sessionPreset(), id); got.Failure == nil {
		t.Fatal("a metric store failure is not a failure")
	}
	if got := newDeploymentMetrics(t, &metricpresettest.Fake{Result: series("1")}).Value(t.Context(), presetWithoutTarget(), id); got.Failure == nil || got.Failure.StoreDown {
		t.Fatalf("a preset with no target type: %+v, want a failure that is not the store's", got.Failure)
	}
	if got := newDeploymentMetrics(t, &metricpresettest.Fake{Result: series("abc")}).Value(t.Context(), sessionPreset(), id); got.Failure == nil || got.Failure.StoreDown {
		t.Fatalf("a value that is not a number: %+v, want a failure that is not the store's", got.Failure)
	}
}

func presetWithoutTarget() metricpreset.MetricPreset {
	return metricpreset.MetricPreset{QueryTemplate: `avg(utilization{${{labels}}})`}
}

func TestTheReasonOfAFailureHasNoCauseAndTheStoreFailureIsMarked(t *testing.T) {
	cause := errors.New(`Post "http://127.0.0.1:9090/api/v1/query": dial tcp 127.0.0.1:9090: connect: connection refused`)
	broken := errcode.NewEntity(metricpreset.Type(), errcode.Read, errcode.Internal).WithMsg("the metric store did not answer").Wrap(cause)
	got := newDeploymentMetrics(t, &metricpresettest.Fake{Err: broken}).Value(t.Context(), sessionPreset(), newDeploymentID())
	if got.Failure == nil || got.Failure.Reason != "the metric store did not answer" || !got.Failure.StoreDown || !errors.Is(got.Failure.Err, cause) {
		t.Fatalf("failure = %+v", got.Failure)
	}
	plain := newDeploymentMetrics(t, &metricpresettest.Fake{Err: cause}).Value(t.Context(), sessionPreset(), newDeploymentID())
	if plain.Failure == nil || strings.Contains(plain.Failure.Reason, "127.0.0.1") {
		t.Fatalf("failure of a plain error = %+v", plain.Failure)
	}
}

func TestDeploymentMetricsReadsAnHTTPMetricStore(t *testing.T) {
	var form string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		form = r.PostForm.Get("query")
		_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"vector","result":[{"metric":{},"value":[1700000000,"95"]}]}}`))
	}))
	t.Cleanup(server.Close)
	prometheus, err := metricpresetservice.NewPrometheus(metricpresetservice.PrometheusOptions{BaseURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	id := entity.NewID[entity.DeploymentKind](uuid.Must(uuid.NewV7()))
	got := newDeploymentMetrics(t, prometheus).Value(context.Background(), sessionPreset(), id)
	if got.Failure != nil || !got.Found || got.Value != 95 {
		t.Fatalf("Value = %+v; want 95 found", got)
	}
	if !strings.Contains(form, id.UUID().String()) {
		t.Fatalf("the query %q does not name the deployment", form)
	}
}
