package metricpresetservice_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/metric"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/datasourceplugin"
	datasourceprometheus "github.com/lablup/backend.ai/internal/datasourceplugin/prometheus"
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

func series(values ...string) metric.Result {
	var out metric.Result
	for _, v := range values {
		out.Result = append(out.Result, metric.Series{Values: []metric.Point{{Value: v}}})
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

// httpStore is the source of the prometheus plugin that queries address.
func httpStore(t *testing.T, o datasourceprometheus.Options, address string) metricpresetservice.MetricStore {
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
	for name, res := range map[string]metric.Result{
		"no series": {},
		"no point":  {Result: []metric.Series{{}}},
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

func TestTheReasonOfAFailureHasNoCause(t *testing.T) {
	cause := errors.New(`Post "http://127.0.0.1:9090/api/v1/query": dial tcp 127.0.0.1:9090: connect: connection refused`)
	broken := errcode.NewEntity(metricpreset.Type(), errcode.Read, errcode.BadGateway).WithMsg("the metric store answer cannot be read").Wrap(cause)
	got := newDeploymentMetrics(t, &metricpresettest.Fake{Err: broken}).Value(t.Context(), sessionPreset(), newDeploymentID())
	if got.Failure == nil || got.Failure.Reason != "the metric store answer cannot be read" || got.Failure.StoreDown || !errors.Is(got.Failure.Err, cause) {
		t.Fatalf("failure = %+v", got.Failure)
	}
	plain := newDeploymentMetrics(t, &metricpresettest.Fake{Err: cause}).Value(t.Context(), sessionPreset(), newDeploymentID())
	if plain.Failure == nil || strings.Contains(plain.Failure.Reason, "127.0.0.1") {
		t.Fatalf("failure of a plain error = %+v", plain.Failure)
	}
}

func TestNoMetricStoreIsAStoreFailure(t *testing.T) {
	got := newDeploymentMetrics(t, &metricpresettest.Fake{Err: metricpreset.StoreNotConfigured()}).Value(t.Context(), sessionPreset(), newDeploymentID())
	if got.Failure == nil || !got.Failure.StoreDown || got.Failure.Reason != "the metric store is not configured" {
		t.Fatalf("failure = %+v", got.Failure)
	}
}

func TestOnlyAConnectionFailureOrA5xxMarksTheStoreDown(t *testing.T) {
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
			prometheus := httpStore(t, datasourceprometheus.Options{MaxResponseBytes: 1024}, server.URL)
			got := newDeploymentMetrics(t, prometheus).Value(t.Context(), sessionPreset(), newDeploymentID())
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
	prometheus := httpStore(t, datasourceprometheus.Options{}, url)
	got := newDeploymentMetrics(t, prometheus).Value(t.Context(), sessionPreset(), newDeploymentID())
	if got.Failure == nil || !got.Failure.StoreDown || strings.Contains(got.Failure.Reason, "127.0.0.1") {
		t.Fatalf("a refused connection: %+v", got.Failure)
	}
}

func TestALongRefusalOfTheMetricStoreIsCut(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"status":"error","error":"` + strings.Repeat("x", 5000) + `"}`))
	}))
	t.Cleanup(server.Close)
	prometheus := httpStore(t, datasourceprometheus.Options{}, server.URL)
	got := newDeploymentMetrics(t, prometheus).Value(t.Context(), sessionPreset(), newDeploymentID())
	if got.Failure == nil || len(got.Failure.Reason) > metricpresetservice.MaxReasonLength {
		t.Fatalf("failure = %+v", got.Failure)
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
	prometheus := httpStore(t, datasourceprometheus.Options{}, server.URL)
	id := entity.NewID[entity.DeploymentKind](uuid.Must(uuid.NewV7()))
	got := newDeploymentMetrics(t, prometheus).Value(context.Background(), sessionPreset(), id)
	if got.Failure != nil || !got.Found || got.Value != 95 {
		t.Fatalf("Value = %+v; want 95 found", got)
	}
	if !strings.Contains(form, id.UUID().String()) {
		t.Fatalf("the query %q does not name the deployment", form)
	}
}

func TestTheReasonIsCutAtACharacterAndHasNoControlCharacter(t *testing.T) {
	long := strings.Repeat("x", metricpresetservice.MaxReasonLength-1) + "\u20ac"
	err := errcode.NewEntity(metricpreset.Type(), errcode.Read, errcode.InvalidInput).WithMsg(long)
	got := newDeploymentMetrics(t, &metricpresettest.Fake{Err: err}).Value(t.Context(), sessionPreset(), newDeploymentID())
	if got.Failure == nil || !utf8.ValidString(got.Failure.Reason) || len(got.Failure.Reason) > metricpresetservice.MaxReasonLength {
		t.Fatalf("reason = %+v", got.Failure)
	}
	ctl := errcode.NewEntity(metricpreset.Type(), errcode.Read, errcode.InvalidInput).WithMsg("a\x00b\nc")
	got = newDeploymentMetrics(t, &metricpresettest.Fake{Err: ctl}).Value(t.Context(), sessionPreset(), newDeploymentID())
	if got.Failure == nil || got.Failure.Reason != "abc" {
		t.Fatalf("reason = %+v", got.Failure)
	}
}

func TestAStoreDownErrorIsAnsweredAsAnUpstreamErrorAndNoStoreAs503(t *testing.T) {
	status := func(handler http.HandlerFunc) (int, string) {
		server := httptest.NewServer(handler)
		t.Cleanup(server.Close)
		prometheus := httpStore(t, datasourceprometheus.Options{}, server.URL)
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
