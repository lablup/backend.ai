//go:build integration

package integration

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"maps"
	"math"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/yaml"

	"github.com/lablup/backend.ai/internal/domain/logquery"
	"github.com/lablup/backend.ai/internal/runtime/kubernetes"
)

// dockerHost is the name of the host of the test in a container.
const dockerHost = "host.docker.internal"

// TestCollectorMetrics runs the Collector of the local stack with its configs of the metrics of
// kernels and of nodes and a VictoriaMetrics, serves it the cAdvisor metrics of testdata/cadvisor,
// the node-exporter metrics of testdata/node-exporter and the Pods and the Node of a kube API, and
// reads what the store holds. A second Collector is that of a Node with no agent id label. The
// configs are those of deploy/k8s/local; the test changes the ports of the kubelet and of
// node-exporter alone. The certificate, the token and the addresses of the kube API and of the
// store are those a Pod of the cluster has. Containers of the network then send metrics over OTLP,
// their addresses being the Pod IPs: a kernel Pod, a replica Pod, a Pod Backend.AI did not make and no Pod.
func TestCollectorMetrics(t *testing.T) {
	var daemonSet appsv1.DaemonSet
	var logs, metrics, nodeMetrics corev1.ConfigMap
	var routes corev1.Secret
	var store appsv1.Deployment
	manifest(t, "otel-collector.yaml", "DaemonSet", &daemonSet)
	manifest(t, "otel-collector.yaml", "ConfigMap", &logs)
	manifest(t, "otel-collector-metrics.yaml", "ConfigMap", &metrics)
	manifest(t, "otel-collector-metrics.yaml", "Secret", &routes)
	manifest(t, "otel-collector-node-metrics.yaml", "ConfigMap", &nodeMetrics)
	manifest(t, "victoriametrics.yaml", "Deployment", &store)

	input, err := os.ReadFile("testdata/node-exporter/metrics.txt")
	if err != nil {
		t.Fatal(err)
	}
	exporterPort, exporterScrapes := newFakeExporter(t, string(input))
	barePort, bareScrapes := newFakeExporter(t, "node_load5 2\n")

	network := "bai-metrics-test-" + uuid.Must(uuid.NewV7()).String()
	docker(t, "network", "create", network)
	t.Cleanup(func() { docker(t, "network", "rm", network) })
	kernel, unmanaged, unknown := newOTLPSender(t, network), newOTLPSender(t, network), newOTLPSender(t, network)
	replicaSender := newOTLPSender(t, network)

	// The node: its kubelet and the kube API, one TLS server.
	a, b := kernelPod("kernel-a", ""), kernelPod("kernel-b", uuid.Must(uuid.NewV7()).String())
	// A replica without a session is of a deployment and of no session or kernel.
	replica := kernelPod("replica", uuid.Must(uuid.NewV7()).String())
	delete(replica.Labels, kubernetes.LabelSession)
	delete(replica.Labels, kubernetes.LabelKernel)
	replica.Labels[kubernetes.LabelWorkload] = replica.Labels[kubernetes.LabelDeployment]
	replica.Labels[kubernetes.LabelReplicaGroup] = uuid.Must(uuid.NewV7()).String()
	replica.Labels[kubernetes.LabelRevision] = uuid.Must(uuid.NewV7()).String()
	replica.Status.PodIP = replicaSender.address
	stray := kernelPod("stray", "")
	delete(stray.Labels, kubernetes.LabelManaged)
	// The address of b is one no container here has.
	a.Status.PodIP, b.Status.PodIP, stray.Status.PodIP = kernel.address, "192.0.2.2", unmanaged.address
	agent := uuid.Must(uuid.NewV7()).String()
	group := uuid.Must(uuid.NewV7()).String()
	node := newFakeNode(t, []corev1.Pod{a, b, replica, stray}, map[string]map[string]string{
		"node": {kubernetes.LabelAgent: agent, kubernetes.LabelResourceGroup: group},
		"bare": {kubernetes.LabelResourceGroup: group},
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

	// The output of the kernel a and of the replica, as the kubelet writes it. The Collector of
	// the Node sends it to a VictoriaLogs.
	logStore := strings.TrimSpace(docker(t, "run", "-d", "--network", network,
		"--network-alias", "victorialogs.bai-logs.svc", "-p", "127.0.0.1::9428", victoriaLogsImage))
	t.Cleanup(func() { docker(t, "rm", "-f", "-v", logStore) })
	logAddress := "http://" + strings.TrimSpace(strings.Split(docker(t, "port", logStore, "9428/tcp"), "\n")[0])
	// Before the Collectors start, so that no send of theirs fails.
	waitUntil(t, "VictoriaLogs", time.Minute, func() bool {
		resp, err := http.Get(logAddress + "/health")
		if err != nil {
			return false
		}
		defer func() { _ = resp.Body.Close() }()
		return resp.StatusCode == http.StatusOK
	})

	dir := t.TempDir()
	account := filepath.Join(dir, "serviceaccount")
	podLogs := filepath.Join(dir, "pods")
	for _, d := range []string{account, podLogs} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, pod := range []corev1.Pod{a, replica} {
		container := filepath.Join(podLogs, fmt.Sprintf("%s_%s_%s", pod.Namespace, pod.Name, pod.UID), "kernel")
		if err := os.MkdirAll(container, 0o755); err != nil {
			t.Fatal(err)
		}
		line := time.Now().UTC().Format(time.RFC3339Nano) + " stdout F of " + pod.Name + "\n"
		if err := os.WriteFile(filepath.Join(container, "0.log"), []byte(line), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	noLogs := filepath.Join(dir, "nologs")
	if err := os.Mkdir(noLogs, 0o755); err != nil {
		t.Fatal(err)
	}
	const kubeletPort = ":10250\""
	config := metrics.Data["config.yaml"]
	if strings.Count(config, kubeletPort) != 1 {
		t.Fatalf("the config has no one target of the port %s", kubeletPort)
	}
	const exporterAddress = "node-exporter.bai-metrics.svc"
	nodeConfig := nodeMetrics.Data["config.yaml"]
	if strings.Count(nodeConfig, exporterAddress+":9100") != 1 {
		t.Fatalf("the config has no one address %s:9100", exporterAddress)
	}
	for path, content := range map[string]string{
		filepath.Join(account, "token"):    "token",
		filepath.Join(account, "ca.crt"):   string(certPEM),
		filepath.Join(dir, "logs.yaml"):    logs.Data["config.yaml"],
		filepath.Join(dir, "routes.yaml"):  routes.StringData["config.yaml"],
		filepath.Join(dir, "metrics.yaml"): strings.Replace(config, kubeletPort, ":"+port+"\"", 1),
		filepath.Join(dir, "node.yaml"):    strings.Replace(nodeConfig, ":9100", ":"+exporterPort, 1),
		filepath.Join(dir, "bare.yaml"):    strings.Replace(nodeConfig, ":9100", ":"+barePort, 1),
	} {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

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

	collector := daemonSet.Spec.Template.Spec.Containers[0]
	var collectors []string
	// The bare Node has none of the Pods, so it reads no output.
	logsOf := map[string]string{"node": podLogs, "bare": noLogs}
	// The Collector of the bare Node has no kubelet to read: its config of nodes alone gives series.
	for _, c := range []struct{ node, kubelet, config string }{
		{"node", dockerHost, "node.yaml"},
		{"bare", "127.0.0.1", "bare.yaml"},
	} {
		args := []string{"run", "-d", "--network", network, "--network-alias", "collector-" + c.node, "--add-host", dockerHost + ":host-gateway",
			"--add-host", exporterAddress + ":host-gateway",
			"--user", "0", "--tmpfs", "/var/lib/otelcol",
			"-v", dir + ":/etc/otelcol:ro", "-v", logsOf[c.node] + ":/var/log/pods:ro",
			"-v", account + ":/var/run/secrets/kubernetes.io/serviceaccount:ro",
			"-e", "KUBERNETES_SERVICE_HOST=" + dockerHost, "-e", "KUBERNETES_SERVICE_PORT=" + port,
			"-e", "KUBE_NODE_NAME=" + c.node, "-e", "KUBE_NODE_IP=" + c.kubelet, "-e", "POD_IP=0.0.0.0",
			collector.Image, "--config=/etc/otelcol/logs.yaml", "--config=/etc/otelcol/metrics.yaml",
			"--config=/etc/otelcol/routes.yaml",
			"--config=/etc/otelcol/" + c.config}
		// The first argument of the DaemonSet is the config of the logs, mounted here as logs.yaml.
		args = append(args, collector.Args[1:]...)
		collectorID := strings.TrimSpace(docker(t, args...))
		collectors = append(collectors, collectorID)
		t.Cleanup(func() {
			if t.Failed() {
				t.Log(docker(t, "logs", "--tail", "50", collectorID))
			}
			docker(t, "rm", "-f", collectorID)
		})
	}

	checkRuntimeLabelOfLogs(t, logAddress, a, replica)

	// What every sender claims: to be the Pod claimed, in the names the store would keep as ids.
	claims := func(claimed corev1.Pod) map[string]string {
		out := map[string]string{
			"k8s.pod.uid": string(claimed.UID), "k8s.pod.ip": claimed.Status.PodIP, "k8s.pod.name": claimed.Name,
			"k8s.namespace.name": claimed.Namespace, "bai_managed": "true",
		}
		for name, key := range map[string]string{
			"backendai_session_id": kubernetes.LabelSession, "backendai.kernel.id": kubernetes.LabelKernel,
			"backendai-user-id": kubernetes.LabelUser, "backendai..domain..id": kubernetes.LabelDomain,
			"exported_backendai_project_id": kubernetes.LabelProject,
		} {
			out[name] = claimed.Labels[key]
		}
		out["backendai.session.id"] = claimed.Labels[kubernetes.LabelSession]
		out["backendai_deployment_id"] = claimed.Labels[kubernetes.LabelDeployment]
		return out
	}
	// The kernel sends last: the exporter keeps the order, so the series of the others would be
	// stored by the time its series is.
	unmanaged.send(t, "unmanaged", claims(a), a.Status.PodIP)
	unknown.send(t, "unknown", claims(a), a.Status.PodIP)
	replicaSender.send(t, "replica", claims(a), a.Status.PodIP)
	kernel.send(t, "kernel", claims(b), b.Status.PodIP)

	// Two scrapes give the rate; the third gets the samples of the second again, and is stored by
	// the time of the fourth.
	waitUntil(t, "four scrapes", 2*time.Minute, func() bool { return node.scrapeCount() >= 4 })
	// The series of the bare Node would be stored by its third scrape.
	waitUntil(t, "three scrapes of node-exporter", 2*time.Minute, func() bool {
		return exporterScrapes.Load() >= 3 && bareScrapes.Load() >= 3
	})
	const want = 16 + 6 + 2
	waitUntil(t, "the series", time.Minute, func() bool { return len(exportSeries(t, address)) >= want })

	type sample struct {
		metric, valueType string
		value             float64
	}
	// The sum of the devices at the first scrape.
	firstDisk := map[string]float64{"io_read": 5096, "io_write": 1100}
	got := map[string][]sample{}
	// The other series, those of nodes, by their labels.
	gotNode := map[string]float64{}
	var gotOTLP []map[string]string
	for _, s := range exportSeries(t, address) {
		if s.Metric["__name__"] == otlpMetric {
			gotOTLP = append(gotOTLP, s.Metric)
			continue
		}
		if s.Metric["__name__"] != "backendai_container_utilization" {
			if low, high := slices.Min(s.Values), slices.Max(s.Values); low != high {
				t.Errorf("%v: the values differ: %v", s.Metric, s.Values)
			}
			gotNode[fmt.Sprint(s.Metric)] = s.Values[0]
			continue
		}
		pod := a
		if s.Metric["backendai_session_id"] == b.Labels[kubernetes.LabelSession] {
			pod = b
		}
		labels := map[string]string{
			"__name__":              "backendai_container_utilization",
			"container_metric_name": s.Metric["container_metric_name"],
			"value_type":            s.Metric["value_type"],
		}
		for label, key := range map[string]string{
			"backendai_domain_id": kubernetes.LabelDomain, "backendai_project_id": kubernetes.LabelProject,
			"backendai_user_id": kubernetes.LabelUser, "backendai_resource_group_id": kubernetes.LabelResourceGroup,
			"backendai_session_id": kubernetes.LabelSession, "backendai_kernel_id": kubernetes.LabelKernel,
		} {
			labels[label] = pod.Labels[key]
		}
		labels["backendai_workload_id"] = pod.Labels[kubernetes.LabelSession]
		labels["backendai_agent_id"] = agent
		labels["backendai_deployment_id"] = "undefined"
		if id := pod.Labels[kubernetes.LabelDeployment]; id != "" {
			labels["backendai_deployment_id"] = id
		}
		if !maps.Equal(s.Metric, labels) {
			t.Errorf("labels of a series of %s:\n got %v\nwant %v", pod.Name, s.Metric, labels)
		}
		if times := slices.Compact(slices.Sorted(slices.Values(s.Timestamps))); len(times) != len(s.Timestamps) {
			t.Errorf("%s %v: samples of one time: %v", pod.Name, s.Metric, s.Timestamps)
		}
		// The disk bytes are the counts of each scrape; every other value is one rate or gauge.
		disk := strings.HasPrefix(s.Metric["container_metric_name"], "io_")
		for _, v := range s.Values {
			if !disk && v != s.Values[0] {
				t.Errorf("%s %v: the values differ: %v", pod.Name, s.Metric, s.Values)
				break
			}
		}
		value := s.Values[0]
		if disk {
			value = slices.Max(s.Values)
			if low := slices.Min(s.Values); low != firstDisk[s.Metric["container_metric_name"]] {
				t.Errorf("%s %v: the least value is %v", pod.Name, s.Metric, low)
			}
		}
		got[pod.Name] = append(got[pod.Name], sample{s.Metric["container_metric_name"], s.Metric["value_type"], math.Round(value*1e6) / 1e6})
	}
	expected := map[string][]sample{
		a.Name: {
			{"cpu_util", "capacity", 1000}, {"cpu_util", "current", 250}, {"cpu_util", "pct", 25},
			{"io_read", "current", 10192}, {"io_write", "current", 3200},
			{"mem", "capacity", 67108864}, {"mem", "current", 33554432}, {"mem", "pct", 50},
			// eth0 and eth1, without lo.
			{"net_rx", "current", 1500}, {"net_tx", "current", 2300},
		},
		// No memory limit: no capacity and no pct. No block I/O: no disk series. The counter of
		// eth1 started again: the rate of eth0 alone.
		b.Name: {
			{"cpu_util", "capacity", 1000}, {"cpu_util", "current", 100}, {"cpu_util", "pct", 10},
			{"mem", "current", 16777216},
			{"net_rx", "current", 200}, {"net_tx", "current", 100},
		},
	}
	for _, samples := range got {
		slices.SortFunc(samples, func(x, y sample) int {
			return strings.Compare(x.metric+" "+x.valueType, y.metric+" "+y.valueType)
		})
	}
	if !maps.EqualFunc(got, expected, slices.Equal[[]sample]) {
		t.Errorf("series:\n got %v\nwant %v", got, expected)
	}

	// The series of OTLP are those of the kernel and of the replica, with the ids of their Pods: none
	// of what they claimed.
	wantOTLP := map[string]string{
		"__name__": otlpMetric, "sender": "kernel", "backendai_agent_id": agent, "backendai_deployment_id": "undefined",
	}
	for label, key := range map[string]string{
		"backendai_domain_id": kubernetes.LabelDomain, "backendai_project_id": kubernetes.LabelProject,
		"backendai_user_id": kubernetes.LabelUser, "backendai_resource_group_id": kubernetes.LabelResourceGroup,
		"backendai_session_id": kubernetes.LabelSession, "backendai_kernel_id": kubernetes.LabelKernel,
	} {
		wantOTLP[label] = a.Labels[key]
	}
	wantOTLP["backendai_workload_id"] = a.Labels[kubernetes.LabelSession]
	deployment := replica.Labels[kubernetes.LabelDeployment]
	wantReplica := map[string]string{
		"__name__": otlpMetric, "sender": "replica", "backendai_agent_id": agent,
		"backendai_deployment_id": deployment, "backendai_workload_id": deployment,
		"backendai_replica_group_id":          replica.Labels[kubernetes.LabelReplicaGroup],
		"backendai_revision_id":               replica.Labels[kubernetes.LabelRevision],
		"backendai_runtime_id":                string(replica.UID),
		"backendai_sessionless_deployment_id": replica.Labels[kubernetes.LabelDeployment],
	}
	for label, key := range map[string]string{
		"backendai_domain_id": kubernetes.LabelDomain, "backendai_project_id": kubernetes.LabelProject,
		"backendai_user_id": kubernetes.LabelUser, "backendai_resource_group_id": kubernetes.LabelResourceGroup,
	} {
		wantReplica[label] = replica.Labels[key]
	}
	slices.SortFunc(gotOTLP, func(x, y map[string]string) int { return strings.Compare(x["sender"], y["sender"]) })
	if !slices.EqualFunc(gotOTLP, []map[string]string{wantOTLP, wantReplica}, maps.Equal[map[string]string, map[string]string]) {
		t.Errorf("series of OTLP:\n got %v\nwant %v", gotOTLP, []map[string]string{wantOTLP, wantReplica})
	}

	// The names and the labels of node-exporter with the ids of the Node: no label of the target of
	// the backendai_ prefix, nothing of the exporter process or of the scrape, and nothing of the
	// Node with no agent id label. The counters keep their values.
	expectedNode := map[string]float64{}
	for _, s := range []struct {
		name   string
		labels map[string]string
		value  float64
	}{
		{"node_cpu_seconds_total", map[string]string{"cpu": "0", "mode": "idle"}, 100.5},
		{"node_cpu_seconds_total", map[string]string{"cpu": "0", "mode": "user"}, 7},
		{"node_memory_MemAvailable_bytes", nil, 1048576},
		{"node_filesystem_avail_bytes", map[string]string{"device": "/dev/vda1", "fstype": "ext4", "mountpoint": "/"}, 2097152},
		{"node_disk_read_bytes_total", map[string]string{"device": "vda"}, 4096},
		{"node_load1", nil, 1},
	} {
		labels := map[string]string{"__name__": s.name, "backendai_agent_id": agent, "backendai_resource_group_id": group}
		maps.Copy(labels, s.labels)
		expectedNode[fmt.Sprint(labels)] = s.value
	}
	if !maps.Equal(gotNode, expectedNode) {
		t.Errorf("series of nodes:\n got %v\nwant %v", gotNode, expectedNode)
	}

	// No Node here has a dcgm-exporter: discovery finds nothing, which is no error.
	for _, id := range collectors {
		for line := range strings.Lines(docker(t, "logs", id)) {
			if strings.Contains(line, "\terror\t") {
				t.Errorf("the Collector logs an error: %s", line)
			}
		}
	}
}

// checkRuntimeLabelOfLogs reads the stream fields of the lines of the kernel Pod and of the
// replica in the VictoriaLogs at address: the replica alone has its Pod UID as the runtime id.
func checkRuntimeLabelOfLogs(t *testing.T, address string, kernel, replica corev1.Pod) {
	t.Helper()
	want := map[string]string{"of " + kernel.Name: "", "of " + replica.Name: string(replica.UID)}
	got := map[string]string{}
	waitUntil(t, "the lines", 2*time.Minute, func() bool {
		resp, err := http.PostForm(address+"/select/logsql/query", url.Values{"query": {"*"}})
		if err != nil {
			return false
		}
		defer func() { _ = resp.Body.Close() }()
		decoder := json.NewDecoder(resp.Body)
		for decoder.More() {
			var row map[string]string
			if err := decoder.Decode(&row); err != nil {
				return false
			}
			stream := row["_stream"]
			_, after, found := strings.Cut(stream, logquery.LabelRuntime+`="`)
			runtime, _, _ := strings.Cut(after, `"`)
			if !found {
				runtime = ""
			}
			got[row["_msg"]] = runtime
		}
		return len(got) >= len(want)
	})
	if !maps.Equal(got, want) {
		t.Errorf("runtime ids of the lines: got %v, want %v", got, want)
	}
}

// otlpMetric is the one name of the senders that the store keeps.
const otlpMetric = "app_requests"

// otlpSender is a container of the network that sends metrics over OTLP.
type otlpSender struct {
	id, address string
}

func newOTLPSender(t *testing.T, network string) otlpSender {
	t.Helper()
	id := strings.TrimSpace(docker(t, "run", "-d", "--network", network, "busybox:1.37", "sleep", "600"))
	t.Cleanup(func() { docker(t, "rm", "-f", id) })
	address := docker(t, "inspect", "-f", "{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}", id)
	return otlpSender{id: id, address: strings.TrimSpace(address)}
}

// send sends to the Collector of the Node a gauge of otlpMetric and metrics of reserved names, with
// claims as the attributes of the resource, the scope and the data points, the label sender and
// forwarded as the address the request says it comes from.
func (s otlpSender) send(t *testing.T, sender string, claims map[string]string, forwarded string) {
	t.Helper()
	type object = map[string]any
	attributes := func(values map[string]string) []object {
		var out []object
		for _, key := range slices.Sorted(maps.Keys(values)) {
			out = append(out, object{"key": key, "value": object{"stringValue": values[key]}})
		}
		return out
	}
	labels := maps.Clone(claims)
	labels["sender"] = sender
	labels["__name__"] = "backendai_container_utilization"
	now := strconv.FormatInt(time.Now().UnixNano(), 10)
	var metrics []object
	for _, name := range []string{
		otlpMetric, "backendai_container_utilization", "backendai.container.utilization",
		"..backendai-container-utilization", "exported_backendai_container_utilization",
	} {
		metrics = append(metrics, object{"name": name, "gauge": object{"dataPoints": []object{
			{"timeUnixNano": now, "asDouble": 1, "attributes": attributes(labels)},
		}}})
	}
	// Stored as backendai_sum, backendai_count and backendai_bucket.
	metrics = append(metrics, object{"name": "backendai", "histogram": object{"aggregationTemporality": 2, "dataPoints": []object{
		{"timeUnixNano": now, "count": "1", "sum": 1, "bucketCounts": []string{"1", "0"}, "explicitBounds": []float64{1}, "attributes": attributes(labels)},
	}}})
	resource := maps.Clone(claims)
	resource["service.name"] = sender
	resource["service.instance.id"] = sender
	body, err := json.Marshal(object{"resourceMetrics": []object{{
		"resource":     object{"attributes": attributes(resource)},
		"scopeMetrics": []object{{"scope": object{"name": sender, "attributes": attributes(claims)}, "metrics": metrics}},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	// The Collector listens once it has read the Pods.
	waitUntil(t, "the OTLP receiver", time.Minute, func() bool {
		return exec.Command("docker", "exec", s.id, "nc", "-z", "collector-node", "4318").Run() == nil
	})
	docker(t, "exec", s.id, "wget", "-q", "-O", "-", "--header", "Content-Type: application/json",
		"--header", "X-Forwarded-For: "+forwarded, "--post-data", string(body), "http://collector-node:4318/v1/metrics")
}

// newFakeExporter serves body as the metrics of a node-exporter on every address of the host, and
// returns its port and the count of the scrapes.
func newFakeExporter(t *testing.T, body string) (string, *atomic.Int64) {
	t.Helper()
	scrapes := &atomic.Int64{}
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		scrapes.Add(1)
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		_, _ = io.WriteString(w, body)
	}))
	listener := replaceListener(t, server)
	server.Start()
	t.Cleanup(server.Close)
	_, port, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	return port, scrapes
}

// replaceListener makes server listen on every address of the host, which a container reaches,
// and returns the listener.
func replaceListener(t *testing.T, server *httptest.Server) net.Listener {
	t.Helper()
	loopback := server.Listener
	defer func() { _ = loopback.Close() }()
	listener, err := net.Listen("tcp", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	server.Listener = listener
	return listener
}

// manifest decodes into out the first object of the kind in the file of deploy/k8s/local.
func manifest(t *testing.T, file, kind string, out any) {
	t.Helper()
	f, err := os.Open(filepath.Join("../../deploy/k8s/local", file))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	decoder := yaml.NewYAMLOrJSONDecoder(f, 4096)
	for {
		var raw json.RawMessage
		if err := decoder.Decode(&raw); err != nil {
			t.Fatalf("%s has no %s: %v", file, kind, err)
		}
		var meta metav1.TypeMeta
		if err := json.Unmarshal(raw, &meta); err != nil {
			t.Fatal(err)
		}
		if meta.Kind != kind {
			continue
		}
		if err := json.Unmarshal(raw, out); err != nil {
			t.Fatal(err)
		}
		return
	}
}

// kernelPod is a kernel Pod as the runtime labels it, of the deployment when it is not empty.
func kernelPod(name, deployment string) corev1.Pod {
	id := func() string { return uuid.Must(uuid.NewV7()).String() }
	labels := map[string]string{
		kubernetes.LabelManaged: "true", kubernetes.LabelDomain: id(), kubernetes.LabelProject: id(),
		kubernetes.LabelUser: id(), kubernetes.LabelResourceGroup: id(), kubernetes.LabelSession: id(),
		kubernetes.LabelKernel: id(), kubernetes.LabelNetwork: id(),
	}
	if deployment != "" {
		labels[kubernetes.LabelDeployment] = deployment
	}
	return corev1.Pod{
		TypeMeta:   metav1.TypeMeta{APIVersion: "v1", Kind: "Pod"},
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "bai-kernel", UID: types.UID(id()), ResourceVersion: "1", Labels: labels},
		Spec:       corev1.PodSpec{NodeName: "node", Containers: []corev1.Container{{Name: "kernel"}}},
	}
}

// fakeNode serves the cAdvisor metrics of a kubelet and the Pods and the Nodes of a kube API.
type fakeNode struct {
	pods []corev1.Pod
	// The Pods of every namespace, which discovery reads: those of dcgm-exporter.
	all []corev1.Pod
	// The labels of the Nodes by their name.
	nodes         map[string]map[string]string
	first, second string

	mu      sync.Mutex
	scrapes int
}

// newFakeNode reads the two inputs and gives each a time, 10 seconds apart.
func newFakeNode(t *testing.T, pods []corev1.Pod, nodes map[string]map[string]string) *fakeNode {
	t.Helper()
	start := time.Now().Add(-20 * time.Second)
	read := func(file string, at time.Time) string {
		b, err := os.ReadFile(filepath.Join("testdata/cadvisor", file))
		if err != nil {
			t.Fatal(err)
		}
		return strings.ReplaceAll(string(b), "__TIME__", strconv.FormatInt(at.UnixMilli(), 10))
	}
	return &fakeNode{pods: pods, nodes: nodes, first: read("first.txt", start), second: read("second.txt", start.Add(10*time.Second))}
}

func (n *fakeNode) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/metrics/cadvisor":
		if r.Header.Get("Authorization") != "Bearer token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		body := n.scrape()
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		_, _ = io.WriteString(w, body)
	case r.URL.Path != "/api/v1/namespaces/bai-kernel/pods" && r.URL.Path != "/api/v1/nodes" && r.URL.Path != "/api/v1/pods":
		w.WriteHeader(http.StatusNotFound)
	case r.URL.Query().Get("sendInitialEvents") == "true":
		// The client then lists and watches.
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_ = json.NewEncoder(w).Encode(metav1.Status{
			TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "Status"},
			Status:   metav1.StatusFailure, Reason: metav1.StatusReasonInvalid, Code: http.StatusUnprocessableEntity,
		})
	case r.URL.Query().Get("watch") == "true":
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = http.NewResponseController(w).Flush()
		<-r.Context().Done()
	case r.URL.Path == "/api/v1/nodes":
		n.serveNode(w, r)
	default:
		n.servePods(w, r)
	}
}

// servePods lists the Pods of the node the request selects: those of the namespace of kernels, or
// those of every namespace.
func (n *fakeNode) servePods(w http.ResponseWriter, r *http.Request) {
	pods := n.pods
	if r.URL.Path == "/api/v1/pods" {
		pods = n.all
	}
	node := strings.TrimPrefix(r.URL.Query().Get("fieldSelector"), "spec.nodeName=")
	var items []corev1.Pod
	for _, pod := range pods {
		if pod.Spec.NodeName == node {
			items = append(items, pod)
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(corev1.PodList{
		TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "PodList"},
		ListMeta: metav1.ListMeta{ResourceVersion: "1"},
		Items:    items,
	})
}

// serveNode lists the one Node the request selects: the Collector asks for its Node alone. The
// labels of the Pods are read from the metadata of the Node, the target of node-exporter from the
// Node itself.
func (n *fakeNode) serveNode(w http.ResponseWriter, r *http.Request) {
	name, ok := strings.CutPrefix(r.URL.Query().Get("fieldSelector"), "metadata.name=")
	labels, found := n.nodes[name]
	if !ok || !found {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	meta := metav1.ObjectMeta{Name: name, UID: types.UID(name), ResourceVersion: "1", Labels: labels}
	w.Header().Set("Content-Type", "application/json")
	if strings.Contains(r.Header.Get("Accept"), "PartialObjectMetadata") {
		_ = json.NewEncoder(w).Encode(metav1.PartialObjectMetadataList{
			TypeMeta: metav1.TypeMeta{APIVersion: "meta.k8s.io/v1", Kind: "PartialObjectMetadataList"},
			ListMeta: metav1.ListMeta{ResourceVersion: "1"},
			Items: []metav1.PartialObjectMetadata{{
				TypeMeta:   metav1.TypeMeta{APIVersion: "meta.k8s.io/v1", Kind: "PartialObjectMetadata"},
				ObjectMeta: meta,
			}},
		})
		return
	}
	_ = json.NewEncoder(w).Encode(corev1.NodeList{
		TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "NodeList"},
		ListMeta: metav1.ListMeta{ResourceVersion: "1"},
		Items: []corev1.Node{{
			ObjectMeta: meta,
			Status:     corev1.NodeStatus{Addresses: []corev1.NodeAddress{{Type: corev1.NodeInternalIP, Address: "192.0.2.1"}}},
		}},
	})
}

// scrape counts a scrape and returns the input it reads.
func (n *fakeNode) scrape() string {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.scrapes++
	if n.scrapes == 1 {
		return n.first
	}
	return n.second
}

func (n *fakeNode) scrapeCount() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.scrapes
}

// selfSigned is a certificate of dockerHost that is its own CA, and its PEM.
func selfSigned(t *testing.T) ([]byte, tls.Certificate) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: dockerHost}, DNSNames: []string{dockerHost},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true,
		KeyUsage:    x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

// series is one series of VictoriaMetrics.
type series struct {
	Metric     map[string]string `json:"metric"`
	Values     []float64         `json:"values"`
	Timestamps []int64           `json:"timestamps"`
}

// exportSeries is every series the VictoriaMetrics at address holds.
func exportSeries(t *testing.T, address string) []series {
	t.Helper()
	resp, err := http.Get(address + "/api/v1/export?match[]=%7B__name__!%3D%22%22%7D")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("export: %d: %s", resp.StatusCode, body)
	}
	var out []series
	decoder := json.NewDecoder(bytes.NewReader(body))
	for decoder.More() {
		var s series
		if err := decoder.Decode(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	return out
}
