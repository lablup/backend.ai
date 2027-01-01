package app_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/domain/metric"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/datasourceplugin"
	datasourceprometheus "github.com/lablup/backend.ai/internal/datasourceplugin/prometheus"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/metricpreset"
	metricpresetservice "github.com/lablup/backend.ai/internal/service/metricpreset"
	workerdeployment "github.com/lablup/backend.ai/internal/store/worker/deployment"
)

// metricStoreServer is a Prometheus query API that answers one value, or a failure when fail is
// set.
type metricStoreServer struct {
	*httptest.Server
	value atomic.Value
	fail  atomic.Bool
	hits  atomic.Int32
}

func newMetricStoreServer(t *testing.T) *metricStoreServer {
	t.Helper()
	m := &metricStoreServer{}
	m.value.Store("0")
	m.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		m.hits.Add(1)
		if m.fail.Load() {
			http.Error(w, "down", http.StatusInternalServerError)
			return
		}
		_, _ = fmt.Fprintf(w, `{"status":"success","data":{"resultType":"vector","result":[{"metric":{},"value":[1700000000,%q]}]}}`, m.value.Load())
	}))
	t.Cleanup(m.Close)
	return m
}

// autoScaleCooldown is the cooldown of a rule, in seconds. The column is at least 1.
const autoScaleCooldown = 1

// autoScaleRule adds a rule that reads a session preset.
func (h *harness) autoScaleRule(dep uuid.UUID) {
	h.autoScaleRuleOf(dep, "'session'", autoScaleCooldown)
}

// brokenAutoScaleRule adds a rule whose preset has no target type, so its metric cannot be read.
func (h *harness) brokenAutoScaleRule(dep uuid.UUID) {
	h.autoScaleRuleOf(dep, "NULL", autoScaleCooldown)
}

func (h *harness) autoScaleRuleOf(dep uuid.UUID, targetType string, cooldown int) {
	preset := h.scan(`INSERT INTO metric_presets (name, rank, target_type, metric_name, query_template, filter_labels, group_labels)
		VALUES ($1, 0, `+targetType+`, 'utilization', 'avg(utilization)', '{}', '{}') RETURNING id`, "mp"+tail())
	h.exec(`INSERT INTO deployment_auto_scaling_rules (deployment_id, metric_preset_id, step_size, cooldown_seconds, min_threshold, max_threshold, min_replicas, max_replicas)
		VALUES ($1, $2, 1, $3, 20, 80, 1, 3)`, dep, preset, cooldown)
}

// cooledRound moves last_triggered_at of the rules of dep out of their cooldown, then runs a round.
func (h *harness) cooledRound(dep uuid.UUID) {
	h.t.Helper()
	h.exec(`UPDATE deployment_auto_scaling_rules SET last_triggered_at = now() - interval '1 hour' WHERE deployment_id = $1`, dep)
	h.round(true)
}

func (h *harness) autoScaleFailures(dep uuid.UUID) int {
	return h.count(`SELECT count(*) FROM transition_history WHERE target_id = $1 AND phase = 'auto_scale' AND result = 'failure'`, dep)
}

func (h *harness) desiredReplicas(dep uuid.UUID) int {
	return h.count(`SELECT COALESCE(desired_replica_count, replica_count) FROM deployments WHERE id = $1`, dep)
}

func newAutoScaleHarness(t *testing.T) (*harness, *metricStoreServer) {
	t.Helper()
	server := newMetricStoreServer(t)
	return newAutoScaleHarnessOn(t, server.URL), server
}

func newAutoScaleHarnessOn(t *testing.T, url string) *harness {
	t.Helper()
	provider, err := datasourceprometheus.NewProvider(datasourceprometheus.Options{})
	if err != nil {
		t.Fatal(err)
	}
	b, err := datasourceprometheus.Bootstrap(url)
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
	return newAutoScaleHarnessWith(t, metrics)
}

func newAutoScaleHarnessWith(t *testing.T, store metricpresetservice.MetricStore) *harness {
	t.Helper()
	metrics, err := metricpresetservice.NewDeploymentMetrics(store, metricpresetservice.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return newHarnessCollab(t, workerdeployment.Collaborators{Sessions: fakeSessions{}, Metrics: metrics})
}

func TestAutoScalingAddsAReplicaOverTheMaxThresholdAndRemovesOneUnderTheMinThreshold(t *testing.T) {
	t.Parallel()
	h, server := newAutoScaleHarness(t)
	d := h.newDeployed(deployment.StrategyRolling, `{}`, 2)
	h.autoScaleRule(d.id)

	server.value.Store("95")
	h.round(true)
	if got := h.desiredReplicas(d.id); got != 3 {
		t.Fatalf("replicas over the max threshold = %d, want 3", got)
	}
	if n := h.count(`SELECT count(*) FROM deployment_auto_scaling_rules WHERE deployment_id = $1 AND last_triggered_at IS NOT NULL`, d.id); n != 1 {
		t.Fatalf("rules with last_triggered_at after a scale = %d, want 1", n)
	}
	h.cooledRound(d.id)
	if got := h.desiredReplicas(d.id); got != 3 {
		t.Fatalf("replicas at max_replicas = %d, want 3", got)
	}

	server.value.Store("5")
	h.cooledRound(d.id)
	if got := h.desiredReplicas(d.id); got != 2 {
		t.Fatalf("replicas under the min threshold = %d, want 2", got)
	}
	h.cooledRound(d.id)
	h.cooledRound(d.id)
	if got := h.desiredReplicas(d.id); got != 1 {
		t.Fatalf("replicas at min_replicas = %d, want 1", got)
	}

	server.value.Store("50")
	h.cooledRound(d.id)
	if got := h.desiredReplicas(d.id); got != 1 {
		t.Fatalf("replicas between the thresholds = %d, want 1", got)
	}
}

func TestAnUnreadableMetricKeepsTheReplicaCountAndRecordsWhy(t *testing.T) {
	t.Parallel()
	h, server := newAutoScaleHarness(t)
	h.retry = true
	d := h.newDeployed(deployment.StrategyRolling, `{}`, 2)
	h.autoScaleRule(d.id)

	server.fail.Store(true)
	h.round(true)
	if got := h.desiredReplicas(d.id); got != 2 {
		t.Fatalf("replicas after a metric store failure = %d, want 2", got)
	}
	reason := h.text(`SELECT message FROM transition_history WHERE target_id = $1 AND phase = 'auto_scale' AND result = 'failure' AND error_code = $2`, d.id, deployment.CodeMetricUnavailable)
	if !strings.Contains(reason, "metric store") {
		t.Fatalf("the reason of the failure row = %q, want the metric store failure", reason)
	}
}

func TestTheReasonOfAnUnreachableMetricStoreHasNoAddress(t *testing.T) {
	t.Parallel()
	url := func() string {
		server := httptest.NewServer(http.NotFoundHandler())
		defer server.Close()
		return server.URL
	}()
	address := strings.TrimPrefix(url, "http://")
	h := newAutoScaleHarnessOn(t, url)
	h.retry = true
	d := h.newDeployed(deployment.StrategyRolling, `{}`, 2)
	h.autoScaleRule(d.id)

	h.round(true)
	reason := h.text(`SELECT message FROM transition_history WHERE target_id = $1 AND phase = 'auto_scale' AND result = 'failure'`, d.id)
	if reason == "" || strings.Contains(reason, address) || strings.Contains(reason, "127.0.0.1") {
		t.Fatalf("the reason of the failure row = %q, want a text with no address", reason)
	}
}

func TestARuleAfterAnUnreadableRuleStillScales(t *testing.T) {
	t.Parallel()
	h, server := newAutoScaleHarness(t)
	d := h.newDeployed(deployment.StrategyRolling, `{}`, 2)
	h.brokenAutoScaleRule(d.id)
	h.autoScaleRule(d.id)

	server.value.Store("95")
	h.round(true)
	if got := h.desiredReplicas(d.id); got != 3 {
		t.Fatalf("replicas = %d, want 3 from the second rule", got)
	}
	if n := h.autoScaleFailures(d.id); n != 0 {
		t.Fatalf("%d failure rows for a deployment the second rule scaled", n)
	}
}

func TestADeploymentWhoseRulesDoNotScaleAndOneFailedGetsAFailureRow(t *testing.T) {
	t.Parallel()
	h, server := newAutoScaleHarness(t)
	h.retry = true
	d := h.newDeployed(deployment.StrategyRolling, `{}`, 2)
	h.brokenAutoScaleRule(d.id)
	h.autoScaleRule(d.id)

	server.value.Store("50")
	h.round(true)
	if got := h.desiredReplicas(d.id); got != 2 {
		t.Fatalf("replicas = %d, want 2", got)
	}
	if n := h.autoScaleFailures(d.id); n != 1 {
		t.Fatalf("failure rows = %d, want 1", n)
	}
}

func TestARuleInItsCooldownIsNotRead(t *testing.T) {
	t.Parallel()
	h, server := newAutoScaleHarness(t)
	d := h.newDeployed(deployment.StrategyRolling, `{}`, 2)
	h.autoScaleRuleOf(d.id, "'session'", 3600)
	h.exec(`UPDATE deployment_auto_scaling_rules SET last_triggered_at = now() WHERE deployment_id = $1`, d.id)

	server.value.Store("95")
	h.round(true)
	if got := h.desiredReplicas(d.id); got != 2 {
		t.Fatalf("replicas = %d, want 2 in the cooldown", got)
	}
	if n := server.hits.Load(); n != 0 {
		t.Fatalf("the metric store was asked %d times for a rule in its cooldown", n)
	}
}

func TestAFailedMetricStoreIsAskedOncePerPass(t *testing.T) {
	t.Parallel()
	h, server := newAutoScaleHarness(t)
	h.retry = true
	first := h.newDeployed(deployment.StrategyRolling, `{}`, 2)
	second := h.newDeployed(deployment.StrategyRolling, `{}`, 2)
	h.autoScaleRule(first.id)
	h.autoScaleRule(second.id)

	server.fail.Store(true)
	h.round(true)
	if n := server.hits.Load(); n != 1 {
		t.Fatalf("the failed metric store was asked %d times, want 1", n)
	}
	for _, id := range []uuid.UUID{first.id, second.id} {
		if n := h.autoScaleFailures(id); n != 1 {
			t.Fatalf("failure rows of %s = %d, want 1", id, n)
		}
	}
}

func TestWithNoMetricStoreARuleFailsAsNotConfigured(t *testing.T) {
	t.Parallel()
	h := newAutoScaleHarnessWith(t, notConfigured{})
	h.retry = true
	d := h.newDeployed(deployment.StrategyRolling, `{}`, 2)
	h.autoScaleRule(d.id)

	h.round(true)
	reason := h.text(`SELECT message FROM transition_history WHERE target_id = $1 AND phase = 'auto_scale' AND result = 'failure'`, d.id)
	if !strings.Contains(reason, "not configured") {
		t.Fatalf("the reason of the failure row = %q, want the metric store not configured", reason)
	}
}

func TestARefusedQueryOfOneDeploymentDoesNotStopTheNext(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusUnprocessableEntity)
			return
		}
		_, _ = fmt.Fprint(w, `{"status":"success","data":{"resultType":"vector","result":[{"metric":{},"value":[1700000000,"95"]}]}}`)
	}))
	t.Cleanup(server.Close)
	h := newAutoScaleHarnessOn(t, server.URL)
	h.retry = true
	first := h.newDeployed(deployment.StrategyRolling, `{}`, 2)
	second := h.newDeployed(deployment.StrategyRolling, `{}`, 2)
	h.autoScaleRule(first.id)
	h.autoScaleRule(second.id)

	h.round(true)
	if n := calls.Load(); n != 2 {
		t.Fatalf("the metric store was asked %d times, want 2", n)
	}
	scaled, failed := 0, 0
	for _, id := range []uuid.UUID{first.id, second.id} {
		if h.desiredReplicas(id) == 3 {
			scaled++
		}
		failed += h.autoScaleFailures(id)
	}
	if scaled != 1 || failed != 1 {
		t.Fatalf("scaled %d and failed %d deployments, want 1 and 1", scaled, failed)
	}
}

// notConfigured is the MetricStore of an installation with no default metric data source.
type notConfigured struct{}

func (notConfigured) Instant(context.Context, string, time.Time) (metric.Result, error) {
	return metric.Result{}, metricpreset.StoreNotConfigured()
}

func (notConfigured) Range(context.Context, string, metric.TimeRange) (metric.Result, error) {
	return metric.Result{}, metricpreset.StoreNotConfigured()
}
