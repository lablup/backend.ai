//go:build integration

package integration

import (
	"crypto/tls"
	"fmt"
	"maps"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	"github.com/lablup/backend.ai/internal/runtime/kubernetes"
)

// TestCollectorGPUMetrics runs the Collectors of two Nodes with the configs of deploy/k8s/local,
// serves them the dcgm-exporter metrics of testdata/dcgm-exporter and reads what the store holds.
// The Node "operator" has the kernel Pods and an exporter Pod of the label of the GPU Operator,
// the Node "release" an exporter Pod of the labels of dcgm-exporter.yaml. The test changes the port
// of the exporter alone. The metrics of each exporter version are stored as the same series.
func TestCollectorGPUMetrics(t *testing.T) {
	for version, file := range map[string]string{"4.8.3": "metrics.txt", "4.9.0": "metrics-4.9.0.txt"} {
		t.Run(version, func(t *testing.T) { testCollectorGPUMetrics(t, "testdata/dcgm-exporter/"+file) })
	}
}

func testCollectorGPUMetrics(t *testing.T, file string) {
	var daemonSet, exporter appsv1.DaemonSet
	var logs, metrics corev1.ConfigMap
	var routes corev1.Secret
	var store appsv1.Deployment
	manifest(t, "otel-collector.yaml", "DaemonSet", &daemonSet)
	manifest(t, "otel-collector.yaml", "ConfigMap", &logs)
	manifest(t, "otel-collector-metrics.yaml", "ConfigMap", &metrics)
	manifest(t, "otel-collector-metrics.yaml", "Secret", &routes)
	manifest(t, "victoriametrics.yaml", "Deployment", &store)
	manifest(t, "dcgm-exporter.yaml", "DaemonSet", &exporter)

	input, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	exporterPort, scrapes := newFakeExporter(t, string(input))
	// The address by which a container reaches the host: the IP of the exporter Pods.
	collector := daemonSet.Spec.Template.Spec.Containers[0]
	hosts := docker(t, "run", "--rm", "--add-host", dockerHost+":host-gateway", "busybox:1.37", "grep", dockerHost, "/etc/hosts")
	hostIP := strings.Fields(hosts)[0]
	if net.ParseIP(hostIP) == nil {
		t.Fatalf("no address of the host: %q", hosts)
	}

	a, b := kernelPod("kernel-a", ""), kernelPod("kernel-b", uuid.Must(uuid.NewV7()).String())
	c, d := kernelPod("kernel-c", ""), kernelPod("kernel-d", "")
	e, f := kernelPod("kernel-e", ""), kernelPod("kernel-f", "")
	stray := kernelPod("stray", "")
	delete(stray.Labels, kubernetes.LabelManaged)
	// A replica without a session, which has the labels of its group and revision.
	replica := kernelPod("replica", uuid.Must(uuid.NewV7()).String())
	delete(replica.Labels, kubernetes.LabelSession)
	delete(replica.Labels, kubernetes.LabelKernel)
	replica.Labels[kubernetes.LabelWorkload] = replica.Labels[kubernetes.LabelDeployment]
	replica.Labels[kubernetes.LabelReplicaGroup] = uuid.Must(uuid.NewV7()).String()
	replica.Labels[kubernetes.LabelRevision] = uuid.Must(uuid.NewV7()).String()
	kernels := []corev1.Pod{a, b, c, d, e, f, replica, stray}
	for i := range kernels {
		kernels[i].Spec.NodeName = "operator"
	}
	exporterPod := func(node, namespace string, labels map[string]string) corev1.Pod {
		name := "exporter-" + node + "-" + namespace
		return corev1.Pod{
			TypeMeta:   metav1.TypeMeta{APIVersion: "v1", Kind: "Pod"},
			ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace, UID: types.UID(name), ResourceVersion: "1", Labels: labels},
			Spec:       corev1.PodSpec{NodeName: node, Containers: []corev1.Container{{Name: "exporter"}}},
			Status:     corev1.PodStatus{Phase: corev1.PodRunning, PodIP: hostIP},
		}
	}
	api := newFakeNode(t, kernels, nil)
	api.all = []corev1.Pod{
		exporterPod("operator", "gpu-operator", map[string]string{"app": "nvidia-dcgm-exporter"}),
		exporterPod("release", "bai-metrics", exporter.Spec.Template.Labels),
	}
	agents := map[string]string{"operator": uuid.Must(uuid.NewV7()).String(), "release": uuid.Must(uuid.NewV7()).String()}
	group := uuid.Must(uuid.NewV7()).String()
	api.nodes = map[string]map[string]string{}
	for node, agent := range agents {
		api.nodes[node] = map[string]string{kubernetes.LabelAgent: agent, kubernetes.LabelResourceGroup: group}
	}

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
	const dcgmPort = ":9400"
	config := metrics.Data["config.yaml"]
	if strings.Count(config, dcgmPort) != 2 {
		t.Fatalf("the config has no two addresses of the port %s", dcgmPort)
	}
	for path, content := range map[string]string{
		filepath.Join(account, "token"):    "token",
		filepath.Join(account, "ca.crt"):   string(certPEM),
		filepath.Join(dir, "logs.yaml"):    logs.Data["config.yaml"],
		filepath.Join(dir, "routes.yaml"):  routes.StringData["config.yaml"],
		filepath.Join(dir, "metrics.yaml"): strings.ReplaceAll(config, dcgmPort, ":"+exporterPort),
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
	for node := range agents {
		// No kubelet: the series of cAdvisor are those of TestCollectorMetrics.
		args := []string{"run", "-d", "--network", network, "--add-host", dockerHost + ":host-gateway",
			"--user", "0", "--tmpfs", "/var/lib/otelcol",
			"-v", dir + ":/etc/otelcol:ro", "-v", podLogs + ":/var/log/pods:ro",
			"-v", account + ":/var/run/secrets/kubernetes.io/serviceaccount:ro",
			"-e", "KUBERNETES_SERVICE_HOST=" + dockerHost, "-e", "KUBERNETES_SERVICE_PORT=" + port,
			"-e", "KUBE_NODE_NAME=" + node, "-e", "KUBE_NODE_IP=127.0.0.1", "-e", "POD_IP=0.0.0.0",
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
	}

	expected := map[string]float64{}
	const mib = 1 << 20
	for _, k := range []struct {
		pod corev1.Pod
		// The GPUs of the kernel summed, the memory in MiB.
		util, gpus, used, total float64
	}{
		{a, 40, 1, 1000, 15360},
		{b, 80, 2, 6000, 30720},
		{c, 50, 1, 3000, 15360},
		{d, 50, 1, 3000, 15360},
		{replica, 60, 1, 6000, 15360},
	} {
		for _, s := range []struct {
			metric, valueType string
			value             float64
		}{
			{"cuda_util", "current", k.util},
			{"cuda_util", "capacity", k.gpus * 100},
			{"cuda_util", "pct", k.util / k.gpus},
			{"cuda_mem", "current", k.used * mib},
			{"cuda_mem", "capacity", k.total * mib},
			{"cuda_mem", "pct", k.used / k.total * 100},
		} {
			labels := kernelSeriesLabels(k.pod, agents["operator"])
			labels["container_metric_name"], labels["value_type"] = s.metric, s.valueType
			expected[fmt.Sprint(labels)] = math.Round(s.value*1e6) / 1e6
		}
	}
	// kernel-e has no free memory: no capacity of cuda_mem. A GPU of kernel-f has no utilization
	// and no used memory: a sum of the other GPU alone is not stored.
	for metric, valueType := range map[[2]string]float64{
		{"cuda_util", "current"}: 30, {"cuda_util", "capacity"}: 100, {"cuda_util", "pct"}: 30,
		{"cuda_mem", "current"}: 5000 * mib,
	} {
		labels := kernelSeriesLabels(e, agents["operator"])
		labels["container_metric_name"], labels["value_type"] = metric[0], metric[1]
		expected[fmt.Sprint(labels)] = valueType
	}
	// One series a GPU, whoever holds it, with the labels of the GPU and the Node alone.
	gpus := []struct{ util, free, used float64 }{
		{40, 14000, 1000}, {10, 13000, 2000}, {70, 11000, 4000}, {50, 12000, 3000}, {0, 15000, 0}, {90, 7000, 8000}, {20, 14900, 100}, {60, 9000, 6000},
	}
	node := []map[string]float64{}
	for _, g := range gpus {
		node = append(node, map[string]float64{"GPU_UTIL": g.util, "FB_FREE": g.free, "FB_USED": g.used, "FB_RESERVED": 360})
	}
	node = append(node,
		map[string]float64{"GPU_UTIL": 30, "FB_USED": 5000, "FB_RESERVED": 360},
		map[string]float64{"GPU_UTIL": 10, "FB_FREE": 14000, "FB_USED": 1000, "FB_RESERVED": 360},
		map[string]float64{"FB_FREE": 15000},
		// The MIG GPU has the values of the whole GPU, not with those of its instances added.
		map[string]float64{"FB_FREE": 12000, "FB_USED": 3000, "FB_RESERVED": 360},
		// The instances alone, as the default devices of the exporter give them: their sum.
		map[string]float64{"FB_FREE": 7000, "FB_USED": 3000, "FB_RESERVED": 200},
	)
	for i, values := range node {
		for _, agent := range agents {
			for name, value := range values {
				labels := map[string]string{
					"__name__": "DCGM_FI_DEV_" + name, "gpu": strconv.Itoa(i), "UUID": fmt.Sprintf("GPU-00000000-0000-0000-0000-%012d", i),
					"modelName": "NVIDIA A100-SXM4-16GB", "backendai_agent_id": agent, "backendai_resource_group_id": group,
				}
				expected[fmt.Sprint(labels)] = value
			}
		}
	}

	waitUntil(t, "two scrapes of each exporter", 2*time.Minute, func() bool { return scrapes.Load() >= 4 })
	waitUntil(t, "the series", time.Minute, func() bool { return len(exportSeries(t, address)) >= len(expected) })

	got := map[string]float64{}
	for _, s := range exportSeries(t, address) {
		got[fmt.Sprint(s.Metric)] = math.Round(s.Values[0]*1e6) / 1e6
		for _, v := range s.Values {
			if v != s.Values[0] {
				t.Errorf("%v: the values differ: %v", s.Metric, s.Values)
				break
			}
		}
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
}

// kernelSeriesLabels are the labels of a series backendai_container_utilization of the kernel of
// pod but container_metric_name and value_type, as for the series of cAdvisor. An id the Pod has
// no label of is absent, and a Pod of no session is told apart by its UID.
func kernelSeriesLabels(pod corev1.Pod, agent string) map[string]string {
	labels := map[string]string{
		"__name__": "backendai_container_utilization", "backendai_agent_id": agent, "backendai_deployment_id": "undefined",
	}
	for label, key := range map[string]string{
		"backendai_domain_id": kubernetes.LabelDomain, "backendai_project_id": kubernetes.LabelProject,
		"backendai_user_id": kubernetes.LabelUser, "backendai_resource_group_id": kubernetes.LabelResourceGroup,
		"backendai_deployment_id": kubernetes.LabelDeployment, "backendai_session_id": kubernetes.LabelSession,
		"backendai_kernel_id": kubernetes.LabelKernel, "backendai_replica_group_id": kubernetes.LabelReplicaGroup,
		"backendai_revision_id": kubernetes.LabelRevision,
	} {
		if id := pod.Labels[key]; id != "" {
			labels[label] = id
		}
	}
	session := pod.Labels[kubernetes.LabelSession]
	if session != "" {
		labels["backendai_workload_id"] = session
		return labels
	}
	labels["backendai_workload_id"] = pod.Labels[kubernetes.LabelWorkload]
	labels["backendai_runtime_id"] = string(pod.UID)
	labels["backendai_sessionless_deployment_id"] = pod.Labels[kubernetes.LabelDeployment]
	return labels
}
