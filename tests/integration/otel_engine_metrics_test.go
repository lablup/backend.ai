//go:build integration

package integration

import (
	"crypto/tls"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"

	"github.com/lablup/backend.ai/internal/runtime/kubernetes"
)

// engineServer is a fake inference engine on every address of the host. It counts the requests and
// keeps their paths.
type engineServer struct {
	port string

	mu    sync.Mutex
	paths []string
}

func newEngine(t *testing.T, handler http.HandlerFunc) *engineServer {
	t.Helper()
	e := &engineServer{}
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		e.record(r.URL.Path)
		handler(w, r)
	}))
	listener := replaceListener(t, server)
	server.Start()
	t.Cleanup(server.Close)
	_, port, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	e.port = port
	return e
}

func (e *engineServer) record(path string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.paths = append(e.paths, path)
}

func (e *engineServer) requests() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.paths)
}

func exposition(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		_, _ = io.WriteString(w, body)
	}
}

// TestCollectorEngineMetrics runs the Collector with the configs of deploy/k8s/local, serves it fake
// inference engines at the address of the host, which is the Pod IP of the Pods, and reads what the
// store holds.
func TestCollectorEngineMetrics(t *testing.T) {
	var daemonSet appsv1.DaemonSet
	var logs, metrics corev1.ConfigMap
	var routes corev1.Secret
	var store appsv1.Deployment
	manifest(t, "otel-collector.yaml", "DaemonSet", &daemonSet)
	manifest(t, "otel-collector.yaml", "ConfigMap", &logs)
	manifest(t, "otel-collector-metrics.yaml", "ConfigMap", &metrics)
	manifest(t, "otel-collector-metrics.yaml", "Secret", &routes)
	manifest(t, "victoriametrics.yaml", "Deployment", &store)

	collector := daemonSet.Spec.Template.Spec.Containers[0]
	hosts := docker(t, "run", "--rm", "--add-host", dockerHost+":host-gateway", "busybox:1.37", "grep", dockerHost, "/etc/hosts")
	hostIP := strings.Fields(hosts)[0]
	if net.ParseIP(hostIP) == nil {
		t.Fatalf("no address of the host: %q", hosts)
	}

	// What an engine claims: to be another session and another Pod, in the labels of a series and
	// of target_info.
	other := uuid.Must(uuid.NewV7()).String()
	claims := fmt.Sprintf(`backendai_session_id="%[1]s",exported_backendai_project_id="%[1]s",backendai_agent_id="%[1]s",`+
		`k8s_pod_name="replica",k8s_namespace_name="bai-kernel",bai_managed="true",bai_pod_name="replica",bai_namespace="bai-kernel"`, other)
	// A label value over 1024 bytes, and one over the 4096 bytes VictoriaMetrics takes by default:
	// the store drops that series alone.
	long := strings.Repeat("a", 2000)
	served := newEngine(t, exposition(`# TYPE vllm:lora_requests_info gauge
vllm:lora_requests_info{running_lora_adapters="`+long+`"} 4
vllm:lora_requests_info{running_lora_adapters="`+strings.Repeat("b", 5000)+`"} 6
# TYPE target_info gauge
target_info{`+claims+`} 1
# TYPE vllm:num_requests_running gauge
vllm:num_requests_running{model_name="m",`+claims+`} 3
# TYPE vllm:prompt_tokens_total counter
vllm:prompt_tokens_total{model_name="m"} 7
# TYPE vllm:time_to_first_token_seconds histogram
vllm:time_to_first_token_seconds_bucket{le="1"} 1
vllm:time_to_first_token_seconds_bucket{le="+Inf"} 2
vllm:time_to_first_token_seconds_sum 3
vllm:time_to_first_token_seconds_count 2
# TYPE backendai_container_utilization gauge
backendai_container_utilization{container_metric_name="mem"} 1
# TYPE backendai histogram
backendai_bucket{le="+Inf"} 1
backendai_sum 1
backendai_count 1
`))
	replicaEngine := newEngine(t, exposition("# TYPE sglang_running gauge\nsglang_running{backendai_deployment_id=\""+other+"\"} 5\n"))
	// Nothing reads it: a Pod with no endpoint, one Backend.AI did not make, one not Ready and the
	// target of a redirect.
	trap := newEngine(t, exposition("trap_metric 1\n"))
	redirect := newEngine(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://"+net.JoinHostPort(hostIP, trap.port)+"/metrics", http.StatusFound)
	})
	var big strings.Builder
	big.WriteString("# TYPE too_big gauge\n")
	for i := 0; big.Len() <= 5<<20; i++ {
		fmt.Fprintf(&big, "too_big{i=\"%d\",pad=\"%s\"} 1\n", i, strings.Repeat("x", 900))
	}
	huge := newEngine(t, exposition(big.String()))
	// A port nothing listens on: an engine that does not answer.
	closedPort := freedPort(t)

	pod := func(name, deployment, port, path string) corev1.Pod {
		p := kernelPod(name, deployment)
		p.Status = corev1.PodStatus{
			Phase: corev1.PodRunning, PodIP: hostIP,
			Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}},
		}
		if port != "" {
			p.Annotations = map[string]string{kubernetes.AnnotationMetricsPort: port, kubernetes.AnnotationMetricsPath: path}
		}
		return p
	}
	session := pod("served", uuid.Must(uuid.NewV7()).String(), served.port, "/metrics")
	// A replica without a session. Its path reads as another host in a URL.
	const path = "@192.0.2.9:9/metrics"
	replica := pod("replica", uuid.Must(uuid.NewV7()).String(), replicaEngine.port, path)
	delete(replica.Labels, kubernetes.LabelSession)
	delete(replica.Labels, kubernetes.LabelKernel)
	replica.Labels[kubernetes.LabelWorkload] = replica.Labels[kubernetes.LabelDeployment]
	replica.Labels[kubernetes.LabelReplicaGroup] = uuid.Must(uuid.NewV7()).String()
	replica.Labels[kubernetes.LabelRevision] = uuid.Must(uuid.NewV7()).String()
	noEndpoint := pod("no-endpoint", "", "", "")
	noEndpoint.Spec.Containers[0].Ports = []corev1.ContainerPort{{ContainerPort: port32(t, trap.port)}}
	stray := pod("stray", "", trap.port, "/metrics")
	delete(stray.Labels, kubernetes.LabelManaged)
	loading := pod("loading", "", trap.port, "/metrics")
	loading.Status.Conditions[0].Status = corev1.ConditionFalse
	kernels := []corev1.Pod{
		session, replica, noEndpoint, stray, loading,
		pod("redirect", "", redirect.port, "/metrics"), pod("huge", "", huge.port, "/metrics"), pod("closed", "", closedPort, "/metrics"),
	}

	agent := uuid.Must(uuid.NewV7()).String()
	api := newFakeNode(t, kernels, map[string]map[string]string{"node": {kubernetes.LabelAgent: agent}})
	certPEM, cert := selfSigned(t)
	server := httptest.NewUnstartedServer(api)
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
		filepath.Join(dir, "routes.yaml"):  routes.StringData["config.yaml"],
		filepath.Join(dir, "metrics.yaml"): metrics.Data["config.yaml"],
	} {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	network := "bai-metrics-test-" + uuid.Must(uuid.NewV7()).String()
	docker(t, "network", "create", network)
	t.Cleanup(func() { docker(t, "network", "rm", network) })
	vm := store.Spec.Template.Spec.Containers[0]
	storeArgs := append([]string{"run", "-d", "--network", network,
		"--network-alias", "victoriametrics.bai-metrics.svc", "-p", "127.0.0.1::8428", vm.Image}, vm.Args...)
	storeID := strings.TrimSpace(docker(t, storeArgs...))
	t.Cleanup(func() { docker(t, "rm", "-f", "-v", storeID) })
	address := "http://" + strings.TrimSpace(strings.Split(docker(t, "port", storeID, "8428/tcp"), "\n")[0])
	waitUntil(t, "VictoriaMetrics", time.Minute, func() bool {
		resp, err := http.Get(address + "/health")
		if err != nil {
			return false
		}
		defer func() { _ = resp.Body.Close() }()
		return resp.StatusCode == http.StatusOK
	})
	args := []string{"run", "-d", "--network", network, "--add-host", dockerHost + ":host-gateway",
		"--user", "0", "--tmpfs", "/var/lib/otelcol",
		"-v", dir + ":/etc/otelcol:ro", "-v", podLogs + ":/var/log/pods:ro",
		"-v", account + ":/var/run/secrets/kubernetes.io/serviceaccount:ro",
		"-e", "KUBERNETES_SERVICE_HOST=" + dockerHost, "-e", "KUBERNETES_SERVICE_PORT=" + port,
		"-e", "KUBE_NODE_NAME=node", "-e", "KUBE_NODE_IP=127.0.0.1", "-e", "POD_IP=0.0.0.0",
		collector.Image, "--config=/etc/otelcol/logs.yaml", "--config=/etc/otelcol/metrics.yaml",
		"--config=/etc/otelcol/routes.yaml"}
	args = append(args, collector.Args[1:]...)
	id := strings.TrimSpace(docker(t, args...))
	t.Cleanup(func() {
		if t.Failed() {
			t.Log(docker(t, "logs", "--tail", "50", id))
		}
		docker(t, "rm", "-f", id)
	})

	waitUntil(t, "three scrapes of each engine", 2*time.Minute, func() bool {
		return !slices.ContainsFunc([]*engineServer{served, replicaEngine, redirect, huge}, func(e *engineServer) bool { return len(e.requests()) < 3 })
	})

	series := func(pod corev1.Pod, name string, labels ...string) string {
		out := kernelSeriesLabels(pod, agent)
		out["__name__"] = name
		for i := 0; i < len(labels); i += 2 {
			out[labels[i]] = labels[i+1]
		}
		return fmt.Sprint(out)
	}
	expected := map[string]float64{
		series(session, "vllm:lora_requests_info", "running_lora_adapters", long): 4,
		series(session, "vllm:num_requests_running", "model_name", "m"):           3,
		series(session, "vllm:prompt_tokens_total", "model_name", "m"):            7,
		series(session, "vllm:time_to_first_token_seconds_bucket", "le", "1"):     1,
		series(session, "vllm:time_to_first_token_seconds_bucket", "le", "+Inf"):  2,
		series(session, "vllm:time_to_first_token_seconds_sum"):                   3,
		series(session, "vllm:time_to_first_token_seconds_count"):                 2,
		series(replica, "sglang_running"):                                         5,
	}
	waitUntil(t, "the series", time.Minute, func() bool { return len(exportSeries(t, address)) >= len(expected) })
	got := map[string]float64{}
	for _, s := range exportSeries(t, address) {
		got[fmt.Sprint(s.Metric)] = s.Values[0]
	}
	if !maps.Equal(got, expected) {
		for labels, value := range got {
			if v, ok := expected[labels]; !ok || v != value {
				t.Errorf("stored: %s %v", labels, value)
			}
		}
		for labels, value := range expected {
			if v, ok := got[labels]; !ok || v != value {
				t.Errorf("want: %s %v", labels, value)
			}
		}
	}
	if paths := trap.requests(); len(paths) != 0 {
		t.Errorf("the Collector read what it must not: %v", paths)
	}
	// The path goes to the Pod address as a path.
	if paths := replicaEngine.requests(); paths[0] != "/"+path {
		t.Errorf("the path of the replica = %q, want %q", paths[0], "/"+path)
	}
	// An engine that does not answer, redirects or answers too much is no error log.
	output := docker(t, "logs", id)
	for line := range strings.Lines(output) {
		if strings.Contains(line, "\terror\t") {
			t.Errorf("the Collector logs an error: %s", line)
		}
	}
	t.Log(output)
}

// freedPort returns a port that is closed once the function has returned.
func freedPort(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := listener.Close(); err != nil {
			t.Error(err)
		}
	}()
	_, port, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	return port
}

func port32(t *testing.T, port string) int32 {
	t.Helper()
	n, err := strconv.ParseInt(port, 10, 32)
	if err != nil {
		t.Fatal(err)
	}
	return int32(n)
}
