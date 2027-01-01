package app_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/datasourceplugin"
	datasourceprometheus "github.com/lablup/backend.ai/internal/datasourceplugin/prometheus"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/metricpreset"
	metricpresetservice "github.com/lablup/backend.ai/internal/service/metricpreset"
	"github.com/lablup/backend.ai/internal/service/metricpreset/metricpresettest"
)

func sessionMetricPreset() metricpreset.MetricPreset {
	target := metricpreset.TargetSession
	return metricpreset.MetricPreset{QueryTemplate: `avg(utilization)`, TargetType: &target}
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

// prometheusMetricStore is the source of the prometheus plugin that queries address.
func prometheusMetricStore(t *testing.T, o datasourceprometheus.Options, address string) metricpresetservice.MetricStore {
	t.Helper()
	provider, err := datasourceprometheus.NewProvider(o)
	if err != nil {
		t.Fatal(err)
	}
	b, err := datasourceprometheus.Bootstrap(address)
	if err != nil {
		t.Fatal(err)
	}
	src, err := provider.Configure(datasourceplugin.Config{Settings: b.Config, Secret: b.Secret})
	if err != nil {
		t.Fatal(err)
	}
	metrics, ok := src.(datasourceplugin.MetricSource)
	if !ok {
		t.Fatalf("%T is not a metric source", src)
	}
	return metrics
}

func TestOnlyAConnectionFailureOrA5xxMarksTheStoreDown(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		handler http.HandlerFunc
		down    bool
	}{
		"500":         {func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(500) }, true},
		"502":         {func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(502) }, true},
		"504":         {func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(504) }, true},
		"503 timeout": {func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(503) }, false},
		"422 refused": {func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(422) }, false},
		"400 refused": {func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(400) }, false},
		"not JSON":    {func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html>")) }, false},
		"error status": {func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"status":"error","errorType":"timeout","error":"x"}`))
		}, false},
		"too large": {func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(strings.Repeat("x", 4096))) }, false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(c.handler)
			t.Cleanup(server.Close)
			prometheus := prometheusMetricStore(t, datasourceprometheus.Options{MaxResponseBytes: 1024}, server.URL)
			got := newDeploymentMetrics(t, prometheus).Value(t.Context(), sessionMetricPreset(), newDeploymentID())
			if got.Failure == nil || got.Failure.StoreDown != c.down {
				t.Fatalf("failure = %+v, want StoreDown %v", got.Failure, c.down)
			}
		})
	}
	url := func() string {
		closed := httptest.NewServer(http.NotFoundHandler())
		defer closed.Close()
		return closed.URL
	}()
	prometheus := prometheusMetricStore(t, datasourceprometheus.Options{}, url)
	got := newDeploymentMetrics(t, prometheus).Value(t.Context(), sessionMetricPreset(), newDeploymentID())
	if got.Failure == nil || !got.Failure.StoreDown || strings.Contains(got.Failure.Reason, "127.0.0.1") {
		t.Fatalf("a refused connection: %+v", got.Failure)
	}
}

func TestALongRefusalOfTheMetricStoreIsCut(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"status":"error","error":"` + strings.Repeat("x", 5000) + `"}`))
	}))
	t.Cleanup(server.Close)
	prometheus := prometheusMetricStore(t, datasourceprometheus.Options{}, server.URL)
	got := newDeploymentMetrics(t, prometheus).Value(t.Context(), sessionMetricPreset(), newDeploymentID())
	if got.Failure == nil || len(got.Failure.Reason) > metricpresetservice.MaxReasonLength {
		t.Fatalf("failure = %+v", got.Failure)
	}
}

func TestDeploymentMetricsReadsAnHTTPMetricStore(t *testing.T) {
	t.Parallel()
	var form string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		form = r.PostForm.Get("query")
		_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"vector","result":[{"metric":{},"value":[1700000000,"95"]}]}}`))
	}))
	t.Cleanup(server.Close)
	prometheus := prometheusMetricStore(t, datasourceprometheus.Options{}, server.URL)
	id := entity.NewID[entity.DeploymentKind](uuid.Must(uuid.NewV7()))
	got := newDeploymentMetrics(t, prometheus).Value(context.Background(), sessionMetricPreset(), id)
	if got.Failure != nil || !got.Found || got.Value != 95 {
		t.Fatalf("Value = %+v; want 95 found", got)
	}
	if !strings.Contains(form, id.UUID().String()) {
		t.Fatalf("the query %q does not name the deployment", form)
	}
}

func TestAStoreDownErrorIsAnsweredAsAnUpstreamErrorAndNoStoreAs503(t *testing.T) {
	t.Parallel()
	status := func(handler http.HandlerFunc) (int, string) {
		server := httptest.NewServer(handler)
		t.Cleanup(server.Close)
		prometheus := prometheusMetricStore(t, datasourceprometheus.Options{}, server.URL)
		_, err := prometheus.Instant(t.Context(), "up", time.Now())
		code, body := problem.Of(err)
		return code, body.ErrorCode
	}
	upstreamStatus, upstreamCode := status(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(503) })
	downStatus, downCode := status(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(500) })
	_, unconfigured := (&metricpresettest.Fake{Err: metricpreset.StoreNotConfigured()}).Instant(t.Context(), "up", time.Now())
	unconfiguredStatus, unconfiguredBody := problem.Of(unconfigured)
	if downStatus != upstreamStatus || downCode != upstreamCode || upstreamStatus != 502 {
		t.Fatalf("upstream %d %s, down %d %s", upstreamStatus, upstreamCode, downStatus, downCode)
	}
	if unconfiguredStatus != 503 || unconfiguredBody.ErrorCode != "metric-preset_read_unavailable" {
		t.Fatalf("unconfigured %d %s", unconfiguredStatus, unconfiguredBody.ErrorCode)
	}
}
