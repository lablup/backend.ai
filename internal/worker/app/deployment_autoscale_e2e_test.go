package app_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	metricpresetservice "github.com/lablup/backend.ai/internal/service/metricpreset"
	workerdeployment "github.com/lablup/backend.ai/internal/store/worker/deployment"
)

// metricStoreServer is a Prometheus query API that answers one value, or a failure when fail is
// set.
type metricStoreServer struct {
	*httptest.Server
	value atomic.Value
	fail  atomic.Bool
}

func newMetricStoreServer(t *testing.T) *metricStoreServer {
	t.Helper()
	m := &metricStoreServer{}
	m.value.Store("0")
	m.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if m.fail.Load() {
			http.Error(w, "down", http.StatusInternalServerError)
			return
		}
		_, _ = fmt.Fprintf(w, `{"status":"success","data":{"resultType":"vector","result":[{"metric":{},"value":[1700000000,%q]}]}}`, m.value.Load())
	}))
	t.Cleanup(m.Close)
	return m
}

func (h *harness) autoScaleRule(dep uuid.UUID) {
	preset := h.scan(`INSERT INTO metric_presets (name, rank, target_type, metric_name, query_template, filter_labels, group_labels)
		VALUES ($1, 0, 'session', 'utilization', 'avg(utilization{${{labels}}})', '{}', '{}') RETURNING id`, "mp"+tail())
	h.exec(`INSERT INTO deployment_auto_scaling_rules (deployment_id, metric_preset_id, step_size, cooldown_seconds, min_threshold, max_threshold, min_replicas, max_replicas)
		VALUES ($1, $2, 1, 0, 20, 80, 1, 3)`, dep, preset)
}

func (h *harness) desiredReplicas(dep uuid.UUID) int {
	return h.count(`SELECT COALESCE(desired_replica_count, replica_count) FROM deployments WHERE id = $1`, dep)
}

func newAutoScaleHarness(t *testing.T) (*harness, *metricStoreServer) {
	t.Helper()
	server := newMetricStoreServer(t)
	prometheus, err := metricpresetservice.NewPrometheus(metricpresetservice.PrometheusOptions{BaseURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	metrics, err := metricpresetservice.NewDeploymentMetrics(prometheus, metricpresetservice.Options{})
	if err != nil {
		t.Fatal(err)
	}
	h := newHarnessCollab(t, workerdeployment.Collaborators{Sessions: fakeSessions{}, Metrics: metrics})
	h.retry = true
	return h, server
}

func TestAutoScalingAddsAReplicaOverTheMaxThresholdAndRemovesOneUnderTheMinThreshold(t *testing.T) {
	h, server := newAutoScaleHarness(t)
	d := h.newDeployed(deployment.StrategyRolling, `{}`, 2)
	h.autoScaleRule(d.id)

	server.value.Store("95")
	h.round(true)
	if got := h.desiredReplicas(d.id); got != 3 {
		t.Fatalf("replicas over the max threshold = %d, want 3", got)
	}
	h.round(true)
	if got := h.desiredReplicas(d.id); got != 3 {
		t.Fatalf("replicas at max_replicas = %d, want 3", got)
	}

	server.value.Store("5")
	h.round(true)
	if got := h.desiredReplicas(d.id); got != 2 {
		t.Fatalf("replicas under the min threshold = %d, want 2", got)
	}
	h.round(true)
	h.round(true)
	if got := h.desiredReplicas(d.id); got != 1 {
		t.Fatalf("replicas at min_replicas = %d, want 1", got)
	}

	server.value.Store("50")
	h.round(true)
	if got := h.desiredReplicas(d.id); got != 1 {
		t.Fatalf("replicas between the thresholds = %d, want 1", got)
	}
}

func TestAnUnreadableMetricKeepsTheReplicaCountAndRecordsWhy(t *testing.T) {
	h, server := newAutoScaleHarness(t)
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
