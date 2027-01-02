//go:build integration

package integration

import (
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"

	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/runtime/kubernetes"
	metricroutesjob "github.com/lablup/backend.ai/internal/worker/periodic/metricroutes"
)

// TestCollectorMetricRoutes runs the Collectors of two Nodes with the configs of deploy/k8s/local
// and the routes Render makes of a link of the Node "node" to a second VictoriaMetrics that asks
// for basic authentication. The metrics of that Node, its kernels and what a kernel sends over
// OTLP are stored there alone, and those of the Node "other" in the default store.
func TestCollectorMetricRoutes(t *testing.T) {
	var daemonSet appsv1.DaemonSet
	var logs, metrics, nodeMetrics corev1.ConfigMap
	var store appsv1.Deployment
	manifest(t, "otel-collector.yaml", "DaemonSet", &daemonSet)
	manifest(t, "otel-collector.yaml", "ConfigMap", &logs)
	manifest(t, "otel-collector-metrics.yaml", "ConfigMap", &metrics)
	manifest(t, "otel-collector-node-metrics.yaml", "ConfigMap", &nodeMetrics)
	manifest(t, "victoriametrics.yaml", "Deployment", &store)
	exporterPort, _ := newFakeExporter(t, "node_load1 1\n")

	// The file holds the password encoded, so its characters of a reference reach the store as they
	// are.
	const user, password = "writer", "pa55$word${env:HOME}"
	routes, err := metricroutesjob.Render(metricroutesjob.Plan{Nodes: map[string]metricroutesjob.Target{"node": {
		ID:          uuid.Must(uuid.NewV7()).String(),
		RemoteWrite: datasource.RemoteWrite{URL: "http://linked:8428/api/v1/write", Username: user, Password: password},
	}}}, "prometheus_remote_write")
	if err != nil {
		t.Fatal(err)
	}

	network := "bai-metrics-test-" + uuid.Must(uuid.NewV7()).String()
	docker(t, "network", "create", network)
	t.Cleanup(func() { docker(t, "network", "rm", network) })
	sender := newOTLPSender(t, network)

	pod := kernelPod("kernel-a", "")
	pod.Status.PodIP = sender.address
	linkedAgent, otherAgent := uuid.Must(uuid.NewV7()).String(), uuid.Must(uuid.NewV7()).String()
	node := newFakeNode(t, []corev1.Pod{pod}, map[string]map[string]string{
		"node":  {kubernetes.LabelAgent: linkedAgent},
		"other": {kubernetes.LabelAgent: otherAgent},
	})
	certPEM, cert := selfSigned(t)
	server := httptest.NewUnstartedServer(node)
	listener := replaceListener(t, server)
	server.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
	server.StartTLS()
	t.Cleanup(server.Close)
	_, port, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	account := filepath.Join(dir, "serviceaccount")
	podLogs := filepath.Join(dir, "pods")
	for _, d := range []string{account, podLogs} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for path, content := range map[string]string{
		filepath.Join(account, "token"):    "token",
		filepath.Join(account, "ca.crt"):   string(certPEM),
		filepath.Join(dir, "logs.yaml"):    logs.Data["config.yaml"],
		filepath.Join(dir, "routes.yaml"):  string(routes),
		filepath.Join(dir, "metrics.yaml"): strings.Replace(metrics.Data["config.yaml"], ":10250\"", ":"+port+"\"", 1),
		filepath.Join(dir, "node.yaml"):    strings.Replace(nodeMetrics.Data["config.yaml"], ":9100", ":"+exporterPort, 1),
	} {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	vm := store.Spec.Template.Spec.Containers[0]
	run := func(alias string, args ...string) string {
		t.Helper()
		all := append([]string{"run", "-d", "--network", network, "--network-alias", alias, "-p", "127.0.0.1::8428", vm.Image}, vm.Args...)
		id := strings.TrimSpace(docker(t, append(all, args...)...))
		t.Cleanup(func() { docker(t, "rm", "-f", "-v", id) })
		address := strings.TrimSpace(strings.Split(docker(t, "port", id, "8428/tcp"), "\n")[0])
		waitUntil(t, "VictoriaMetrics", time.Minute, func() bool {
			resp, err := http.Get("http://" + address + "/health")
			if err != nil {
				return false
			}
			defer func() { _ = resp.Body.Close() }()
			return resp.StatusCode == http.StatusOK
		})
		return address
	}
	fallback := "http://" + run("victoriametrics.bai-metrics.svc")
	linked := (&url.URL{
		Scheme: "http", User: url.UserPassword(user, password),
		Host: run("linked", "-httpAuth.username="+user, "-httpAuth.password="+password),
	}).String()

	collector := daemonSet.Spec.Template.Spec.Containers[0]
	for _, c := range []struct{ node, kubelet string }{{"node", dockerHost}, {"other", "127.0.0.1"}} {
		args := []string{"run", "-d", "--network", network, "--network-alias", "collector-" + c.node, "--add-host", dockerHost + ":host-gateway",
			"--add-host", "node-exporter.bai-metrics.svc:host-gateway",
			"--user", "0", "--tmpfs", "/var/lib/otelcol",
			"-v", dir + ":/etc/otelcol:ro", "-v", podLogs + ":/var/log/pods:ro",
			"-v", account + ":/var/run/secrets/kubernetes.io/serviceaccount:ro",
			"-e", "KUBERNETES_SERVICE_HOST=" + dockerHost, "-e", "KUBERNETES_SERVICE_PORT=" + port,
			"-e", "KUBE_NODE_NAME=" + c.node, "-e", "KUBE_NODE_IP=" + c.kubelet, "-e", "POD_IP=0.0.0.0",
			collector.Image, "--config=/etc/otelcol/logs.yaml", "--config=/etc/otelcol/metrics.yaml",
			"--config=/etc/otelcol/routes.yaml", "--config=/etc/otelcol/node.yaml"}
		args = append(args, collector.Args[1:]...)
		id := strings.TrimSpace(docker(t, args...))
		t.Cleanup(func() {
			if t.Failed() {
				t.Log(docker(t, "logs", "--tail", "50", id))
			}
			docker(t, "rm", "-f", id)
		})
	}
	sender.send(t, "kernel", map[string]string{}, pod.Status.PodIP)

	// The names and agents of the series a store holds.
	stored := func(address string) []string {
		var out []string
		for _, s := range exportSeries(t, address) {
			out = append(out, s.Metric["__name__"]+" "+s.Metric["backendai_agent_id"])
		}
		return out
	}
	toLinked := []string{"node_load1 " + linkedAgent, otlpMetric + " " + linkedAgent, "backendai_container_utilization " + linkedAgent}
	waitUntil(t, "the series of the stores", 2*time.Minute, func() bool {
		got := stored(linked)
		for _, want := range toLinked {
			if !slices.Contains(got, want) {
				return false
			}
		}
		return slices.Contains(stored(fallback), "node_load1 "+otherAgent)
	})
	for _, s := range stored(fallback) {
		if s != "node_load1 "+otherAgent {
			t.Errorf("the default store holds %q", s)
		}
	}
	for _, s := range stored(linked) {
		if strings.HasSuffix(s, otherAgent) {
			t.Errorf("the linked store holds %q", s)
		}
	}
}
