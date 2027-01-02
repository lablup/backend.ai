package metricroutesjob_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/yaml"

	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/entity"
	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/reconcile"
	"github.com/lablup/backend.ai/internal/worker/environment"
	metricroutesjob "github.com/lablup/backend.ai/internal/worker/periodic/metricroutes"
)

const installed = "prometheus_remote_write"

// source is a data source that sends to host, nowhere with an empty host.
func source(host string) datasource.Connection {
	id := entity.NewID[datasourceentity.Kind](uuid.Must(uuid.NewV7()))
	return datasource.Connection{ID: id, Name: host, Kind: "prometheus"}
}

// writers sends a data source to the host of its name.
type writers struct{}

func (writers) RemoteWrite(conn datasource.Connection) (datasource.RemoteWrite, bool, error) {
	if conn.Name == "" {
		return datasource.RemoteWrite{}, false, nil
	}
	return datasource.RemoteWrite{URL: "http://" + conn.Name + "/api/v1/write", Username: "u", Password: "pa55$word"}, true, nil
}

type store struct {
	fallback *datasource.Connection
	links    []datasource.NodeLink
}

func (s *store) Default(context.Context, datasource.Signal) (datasource.Connection, bool, error) {
	if s.fallback == nil {
		return datasource.Connection{}, false, nil
	}
	return *s.fallback, true, nil
}

func (s *store) NodeLinks(context.Context, entity.ExecutionEnvironmentID, datasource.Signal) ([]datasource.NodeLink, error) {
	return s.links, nil
}

// cluster is an Environment that records the file written to it.
type cluster struct {
	environment.Environment
	content []byte
}

func (c *cluster) ApplyCollectorFile(_ context.Context, f datasource.CollectorFile) (datasource.CollectorWrite, error) {
	c.content = f.Content
	return datasource.CollectorWrite{Secret: true}, nil
}

// runtimes are the environments of the kind kubernetes by their order.
type runtimes struct {
	envs      []*cluster
	addresses []string
}

func one(c *cluster) runtimes {
	return runtimes{envs: []*cluster{c}, addresses: []string{"https://a"}}
}

func environmentID(i int) entity.ExecutionEnvironmentID {
	return entity.NewID[entity.ExecutionEnvironmentKind](uuid.UUID{15: byte(i)})
}

func (runtimes) Loaded() bool { return true }

func (r runtimes) IDs() []entity.ExecutionEnvironmentID {
	out := make([]entity.ExecutionEnvironmentID, len(r.envs))
	for i := range out {
		out[i] = environmentID(i)
	}
	return out
}

func (r runtimes) Lookup(id entity.ExecutionEnvironmentID) (environment.Registered, bool) {
	for i, env := range r.envs {
		if environmentID(i) == id {
			reg := executionenvironment.Registration{}
			reg.Kind, reg.Name, reg.APIAddress = executionenvironment.KindKubernetes, "cluster", &r.addresses[i]
			return environment.Registered{Registration: reg, Env: env}, true
		}
	}
	return environment.Registered{}, false
}

type file struct {
	Connectors map[string]struct {
		DefaultPipelines []string `json:"default_pipelines"`
		Table            []struct {
			Condition string   `json:"condition"`
			Pipelines []string `json:"pipelines"`
		} `json:"table"`
	} `json:"connectors"`
	Exporters map[string]struct {
		Endpoint string            `json:"endpoint"`
		Headers  map[string]string `json:"headers"`
	} `json:"exporters"`
	Service struct {
		Pipelines map[string]struct {
			Exporters []string `json:"exporters"`
		} `json:"pipelines"`
	} `json:"service"`
}

// endpoint is the address the connector sends the metrics of node to, the name of the exporter of
// the install for that one.
func (f file) endpoint(t *testing.T, connector, node string) string {
	t.Helper()
	r := f.Connectors[connector]
	pipelines := r.DefaultPipelines
	for _, route := range r.Table {
		if strings.Contains(route.Condition, `== "`+node+`"`) {
			pipelines = route.Pipelines
		}
	}
	name := f.Service.Pipelines[pipelines[0]].Exporters[0]
	if e, ok := f.Exporters[name]; ok {
		return e.Endpoint
	}
	return name
}

func TestTheRoutesFollowTheDataSourcesOfTheNodes(t *testing.T) {
	var logged bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	def, a, b, bare := source("default"), source("a"), source("b"), source("")
	s, c := &store{}, &cluster{}
	job, err := metricroutesjob.New(metricroutesjob.Deps{Store: s, Runtimes: one(c), Writers: writers{}, Clock: reconcile.SystemClock{}}, metricroutesjob.Options{})
	if err != nil {
		t.Fatal(err)
	}
	pass := func() file {
		t.Helper()
		if err := job.Once(t.Context()); err != nil {
			t.Fatal(err)
		}
		var out file
		if err := json.Unmarshal(c.content, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	want := func(f file, node, endpoint, otlp string) {
		t.Helper()
		if got := f.endpoint(t, metricroutesjob.Connector, node); got != endpoint {
			t.Errorf("%s sends to %s, want %s", node, got, endpoint)
		}
		if got := f.endpoint(t, metricroutesjob.OTLPConnector, node); got != otlp {
			t.Errorf("%s sends OTLP to %s, want %s", node, got, otlp)
		}
	}
	const urlOfA, urlOfB, urlOfDefault = "http://a/api/v1/write", "http://b/api/v1/write", "http://default/api/v1/write"

	want(pass(), "node-1", installed, installed+"/otlp")

	s.links = []datasource.NodeLink{{Node: "node-1", Source: a}, {Node: "node-2", Source: bare}}
	f := pass()
	want(f, "node-1", urlOfA, urlOfA)
	want(f, "node-2", installed, installed+"/otlp")
	want(f, "a-new-node", installed, installed+"/otlp")
	// Two queues of each data source, and the basic authentication of its secret.
	if len(f.Exporters) != 2 {
		t.Fatalf("exporters = %v, want two", f.Exporters)
	}
	for name, e := range f.Exporters {
		if e.Headers["Authorization"] != "Basic dTpwYTU1JHdvcmQ=" {
			t.Errorf("headers of %s = %v", name, e.Headers)
		}
	}
	if !strings.Contains(logged.String(), "node-2") {
		t.Error("no warning of the node whose data source has no remote_write_url")
	}

	s.fallback = &def
	s.links = []datasource.NodeLink{{Node: "node-1", Source: b}, {Node: "node-2", Source: def}}
	f = pass()
	want(f, "node-1", urlOfB, urlOfB)
	want(f, "node-2", urlOfDefault, urlOfDefault)
	want(f, "a-new-node", urlOfDefault, urlOfDefault)

	first := bytes.Clone(c.content)
	if pass(); !bytes.Equal(first, c.content) {
		t.Error("the same input gave another file")
	}
	if strings.Contains(logged.String(), "pa55") {
		t.Errorf("the log holds the password: %s", logged.String())
	}
}

func TestOneExecutionEnvironmentOfAClusterIsWritten(t *testing.T) {
	first, second, other := &cluster{}, &cluster{}, &cluster{}
	job, err := metricroutesjob.New(metricroutesjob.Deps{
		Store: &store{}, Writers: writers{}, Clock: reconcile.SystemClock{},
		Runtimes: runtimes{envs: []*cluster{first, second, other}, addresses: []string{"https://a", "https://a", "https://b"}},
	}, metricroutesjob.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := job.Once(t.Context()); err != nil {
		t.Fatal(err)
	}
	if first.content == nil || second.content != nil || other.content == nil {
		t.Fatalf("written = %t, %t, %t, want the first of a cluster alone", first.content != nil, second.content != nil, other.content != nil)
	}
}

// The values of the file are not read as references of the Collector.
func TestRenderEscapesTheAddress(t *testing.T) {
	got, err := metricroutesjob.Render(metricroutesjob.Plan{Default: &metricroutesjob.Target{
		ID: "x", RemoteWrite: datasource.RemoteWrite{URL: "http://a/w$rite?t=${env:HOME}"},
	}}, installed)
	if err != nil {
		t.Fatal(err)
	}
	if want := "http://a/w$$rite?t=$${env:HOME}"; !strings.Contains(string(got), want) {
		t.Fatalf("the file has no %s:\n%s", want, got)
	}
}

// The Secret of the install is the file of a cluster with no data source.
func TestTheSecretOfTheInstallIsTheFileOfNoDataSource(t *testing.T) {
	manifest, err := os.Open("../../../../deploy/k8s/local/otel-collector-metrics.yaml")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = manifest.Close() })
	decoder := yaml.NewYAMLOrJSONDecoder(manifest, 4096)
	var secret corev1.Secret
	for secret.Kind != "Secret" {
		secret = corev1.Secret{}
		if err := decoder.Decode(&secret); err != nil {
			if errors.Is(err, io.EOF) {
				t.Fatal("the manifest has no Secret")
			}
			t.Fatal(err)
		}
	}
	want, err := metricroutesjob.Render(metricroutesjob.Plan{}, installed)
	if err != nil {
		t.Fatal(err)
	}
	if got := secret.StringData["config.yaml"]; got != string(want) {
		t.Fatalf("the Secret of the manifest:\n%s\nwant\n%s", got, want)
	}
}
