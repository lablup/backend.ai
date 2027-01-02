//go:build integration

package integration

import (
	"context"
	"fmt"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	appsv1 "k8s.io/api/apps/v1"

	metrictargetsrest "github.com/lablup/backend.ai/internal/api/rest/metrictargets"
	"github.com/lablup/backend.ai/internal/domain/entity"
	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
	"github.com/lablup/backend.ai/internal/domain/metrictarget"
)

// prometheusImage is that of the local stack of docker-compose.halfstack-main.yml.
const prometheusImage = "prom/prometheus:v3.1.0"

type fixedTargets struct {
	agents  []metrictarget.Agent
	kernels []metrictarget.Kernel
}

func (t fixedTargets) ListAgentTargets(context.Context) ([]metrictarget.Agent, error) {
	return t.agents, nil
}

func (t fixedTargets) ListKernelTargets(context.Context) ([]metrictarget.Kernel, error) {
	return t.kernels, nil
}

// TestPrometheusAgentCollectsMetricTargets runs a Prometheus agent with deploy/prometheus/agent.yaml
// against the metric targets of the Manager and two VictoriaMetrics, one per data source. Two
// agents serve the series of every kernel on one address each, with ids of their own. The config
// is that file; the test changes the port of the Manager alone.
func TestPrometheusAgentCollectsMetricTargets(t *testing.T) {
	var store appsv1.Deployment
	manifest(t, "victoriametrics.yaml", "Deployment", &store)
	raw, err := os.ReadFile("../../deploy/prometheus/agent.yaml")
	if err != nil {
		t.Fatal(err)
	}

	newID := func() uuid.UUID { return uuid.Must(uuid.NewV7()) }
	source := func(last byte) *metrictarget.DataSource {
		return &metrictarget.DataSource{ID: entity.NewID[datasourceentity.Kind](uuid.UUID{15: last}), Name: "store-" + strconv.Itoa(int(last))}
	}
	group := entity.NewID[entity.ResourceGroupKind](newID())
	agentA := metrictarget.Agent{ID: entity.NewID[entity.AgentKind](newID()), ResourceGroupID: group, Addr: "tcp://agent-a:6001", DataSource: source(0x0a)}
	agentB := metrictarget.Agent{ID: entity.NewID[entity.AgentKind](newID()), ResourceGroupID: group, Addr: "tcp://agent-b:6001", DataSource: source(0x0b)}
	kernel := func(agent metrictarget.Agent) metrictarget.Kernel {
		return metrictarget.Kernel{
			Agent: agent, DomainID: entity.NewID[entity.DomainKind](newID()), ProjectID: entity.NewID[entity.ProjectKind](newID()),
			SessionID: entity.NewID[entity.SessionKind](newID()), KernelID: entity.NewFieldID[entity.KernelKind](newID()),
		}
	}
	first, second, third := kernel(agentA), kernel(agentA), kernel(agentB)
	kernels := []metrictarget.Kernel{first, second, third}
	stray := newID().String()
	forged := newID().String()

	// Every agent answers the series of all the kernels, those of the other agent included: a
	// target keeps the series of its kernel alone.
	var body strings.Builder
	series := func(kernelID string, value int, extra string) {
		fmt.Fprintf(&body, "backendai_container_utilization{container_metric_name=\"mem\",value_type=\"current\",agent_id=\"old\",kernel_id=%q,session_id=\"old\",user_id=\"old\",project_id=\"old\"%s} %d\n", kernelID, extra, value)
	}
	series(first.KernelID.UUID().String(), 1, fmt.Sprintf(",backendai_session_id=%q", forged))
	series(second.KernelID.UUID().String(), 2, fmt.Sprintf(",backendai_kernel_id=%q", first.KernelID.UUID()))
	series(third.KernelID.UUID().String(), 3, "")
	series(stray, 4, "")
	fmt.Fprintf(&body, "backendai_device_utilization{device_metric_name=\"gpu\",device_id=\"0\",value_type=\"current\",agent_id=\"old\",backendai_session_id=%q} 5\n", forged)
	exporterPort, _ := newFakeExporter(t, body.String())
	port, err := strconv.Atoi(exporterPort)
	if err != nil {
		t.Fatal(err)
	}

	token := newID().String()
	mux := http.NewServeMux()
	metrictargetsrest.Mount(mux, "/api", fixedTargets{agents: []metrictarget.Agent{agentA, agentB}, kernels: kernels},
		metrictargetsrest.Options{Token: token, MetricPort: port})
	manager := httptest.NewUnstartedServer(mux)
	listener := replaceListener(t, manager)
	manager.Start()
	t.Cleanup(manager.Close)
	_, managerPort, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}

	const managerAddress = "backendai-manager:8091"
	config := string(raw)
	if strings.Count(config, "http://"+managerAddress) != 2 {
		t.Fatalf("the config has not two targets of %s", managerAddress)
	}
	config = strings.ReplaceAll(config, "http://"+managerAddress, "http://backendai-manager:"+managerPort)
	dir := t.TempDir()
	// The Prometheus of the image runs as nobody, which reads the files through the directory.
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for file, content := range map[string]string{"agent.yaml": config, "manager-token": token + "\n"} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	network := "bai-targets-test-" + newID().String()
	docker(t, "network", "create", network)
	t.Cleanup(func() { docker(t, "network", "rm", network) })
	vm := store.Spec.Template.Spec.Containers[0]
	newStore := func(alias string) string {
		args := append([]string{"run", "-d", "--network", network, "--network-alias", alias, "-p", "127.0.0.1::8428", vm.Image}, vm.Args...)
		id := strings.TrimSpace(docker(t, args...))
		t.Cleanup(func() { docker(t, "rm", "-f", "-v", id) })
		address := "http://" + strings.TrimSpace(strings.Split(docker(t, "port", id, "8428/tcp"), "\n")[0])
		waitUntil(t, alias, time.Minute, func() bool {
			resp, err := http.Get(address + "/health")
			if err != nil {
				return false
			}
			defer func() { _ = resp.Body.Close() }()
			return resp.StatusCode == http.StatusOK
		})
		return address
	}
	storeA, storeB := newStore("victoriametrics-a"), newStore("victoriametrics-b")

	prometheus := strings.TrimSpace(docker(t, "run", "-d", "--network", network,
		"--add-host", "backendai-manager:host-gateway", "--add-host", "agent-a:host-gateway", "--add-host", "agent-b:host-gateway",
		"-v", dir+":/etc/prometheus:ro", prometheusImage,
		"--agent", "--config.file=/etc/prometheus/agent.yaml", "--storage.agent.path=/tmp/agent"))
	t.Cleanup(func() {
		if t.Failed() {
			t.Log(docker(t, "logs", "--tail", "50", prometheus))
		}
		docker(t, "rm", "-f", "-v", prometheus)
	})

	// stored is the series of the backendai_ metrics of a store, by their labels.
	stored := func(address string) map[string]float64 {
		out := map[string]float64{}
		for _, s := range exportSeries(t, address) {
			if strings.HasPrefix(s.Metric["__name__"], "backendai_") {
				out[fmt.Sprint(s.Metric)] = slices.Max(s.Values)
			}
		}
		return out
	}
	// The labels Prometheus itself sets on every series of a target.
	labelsOf := func(name, job string, agent metrictarget.Agent, extra map[string]string) string {
		labels := map[string]string{
			"__name__": name, "job": job, "instance": "agent-a:" + exporterPort,
			"backendai_agent_id": agent.ID.UUID().String(), "backendai_resource_group_id": group.UUID().String(),
		}
		if agent.ID == agentB.ID {
			labels["instance"] = "agent-b:" + exporterPort
		}
		maps.Copy(labels, extra)
		return fmt.Sprint(labels)
	}
	expected := func(agent metrictarget.Agent, values map[float64]metrictarget.Kernel) map[string]float64 {
		out := map[string]float64{labelsOf("backendai_device_utilization", "backendai-agent", agent,
			map[string]string{"device_metric_name": "gpu", "device_id": "0", "value_type": "current"}): 5}
		for value, k := range values {
			out[labelsOf("backendai_container_utilization", "backendai-session", agent, map[string]string{
				"container_metric_name": "mem", "value_type": "current",
				"backendai_domain_id": k.DomainID.UUID().String(), "backendai_project_id": k.ProjectID.UUID().String(),
				"backendai_user_id": "undefined", "backendai_deployment_id": "undefined",
				"backendai_session_id": k.SessionID.UUID().String(), "backendai_kernel_id": k.KernelID.UUID().String(),
				"backendai_workload_id": k.SessionID.UUID().String(),
			})] = value
		}
		return out
	}
	wantA := expected(agentA, map[float64]metrictarget.Kernel{1: first, 2: second})
	wantB := expected(agentB, map[float64]metrictarget.Kernel{3: third})
	waitUntil(t, "the series", 2*time.Minute, func() bool {
		return len(stored(storeA)) >= len(wantA) && len(stored(storeB)) >= len(wantB)
	})
	// One more scrape, so a series that should be left out would be stored by now.
	time.Sleep(15 * time.Second)
	if got := stored(storeA); !maps.Equal(got, wantA) {
		t.Errorf("series of the first data source:\n got %v\nwant %v", got, wantA)
	}
	if got := stored(storeB); !maps.Equal(got, wantB) {
		t.Errorf("series of the second data source:\n got %v\nwant %v", got, wantB)
	}
	// No series of any name keeps the temporary label of the data source.
	for _, address := range []string{storeA, storeB} {
		for _, s := range exportSeries(t, address) {
			if _, ok := s.Metric["tmp_data_source_id"]; ok {
				t.Errorf("a stored series keeps the temporary label: %v", s.Metric)
			}
		}
	}
}
