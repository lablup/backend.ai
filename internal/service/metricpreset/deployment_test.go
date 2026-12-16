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

func TestDeploymentMetricsQueriesTheDeploymentAndReturnsTheFirstValue(t *testing.T) {
	store := &metricpresettest.Fake{Result: series("42.5", "7")}
	id := entity.NewID[entity.DeploymentKind](uuid.Must(uuid.NewV7()))
	got, ok, err := newDeploymentMetrics(t, store).Value(t.Context(), sessionPreset(), id)
	if err != nil || !ok || got != 42.5 {
		t.Fatalf("Value = %v, %v, %v; want 42.5, true, nil", got, ok, err)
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
			_, ok, err := newDeploymentMetrics(t, &metricpresettest.Fake{Result: res}).Value(t.Context(), sessionPreset(), entity.NewID[entity.DeploymentKind](uuid.Must(uuid.NewV7())))
			if err != nil || ok {
				t.Fatalf("Value ok = %v, err = %v; want false, nil", ok, err)
			}
		})
	}
}

func TestDeploymentMetricsFailsForAStoreFailureAndAPresetItCannotRun(t *testing.T) {
	id := entity.NewID[entity.DeploymentKind](uuid.Must(uuid.NewV7()))
	if _, _, err := newDeploymentMetrics(t, &metricpresettest.Fake{Err: errors.New("down")}).Value(t.Context(), sessionPreset(), id); err == nil {
		t.Fatal("a metric store failure is not an error")
	}
	if _, _, err := newDeploymentMetrics(t, &metricpresettest.Fake{Result: series("1")}).Value(t.Context(), presetWithoutTarget(), id); err == nil {
		t.Fatal("a preset with no target type is not an error")
	}
	if _, _, err := newDeploymentMetrics(t, &metricpresettest.Fake{Result: series("abc")}).Value(t.Context(), sessionPreset(), id); err == nil {
		t.Fatal("a value that is not a number is not an error")
	}
}

func presetWithoutTarget() metricpreset.MetricPreset {
	return metricpreset.MetricPreset{QueryTemplate: `avg(utilization{${{labels}}})`}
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
	got, ok, err := newDeploymentMetrics(t, prometheus).Value(context.Background(), sessionPreset(), id)
	if err != nil || !ok || got != 95 {
		t.Fatalf("Value = %v, %v, %v; want 95, true, nil", got, ok, err)
	}
	if !strings.Contains(form, id.UUID().String()) {
		t.Fatalf("the query %q does not name the deployment", form)
	}
}
