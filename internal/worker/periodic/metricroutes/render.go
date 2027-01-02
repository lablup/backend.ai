package metricroutesjob

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/lablup/backend.ai/internal/domain/datasource"
)

// The connectors of the file the base config of the Collector sends to.
const (
	Connector     = "routing/metrics"
	OTLPConnector = "routing/otlp"
)

// nodeName is what a node may be named, so that it stands in a condition as it is.
const nodeName = `^[a-z0-9]([a-z0-9.-]*[a-z0-9])?$`

// ownNode is the name of the node of the Collector that reads the file.
const ownNode = `"${env:KUBE_NODE_NAME}"`

// The settings of the exporters of the data sources, those of the exporter of the install.
const (
	queueSize    = 100
	numConsumers = 1
	retryFor     = "1m"
)

// Target is a data source nodes send to.
type Target struct {
	// ID names its exporters.
	ID string
	datasource.RemoteWrite
}

// Plan is what a file holds.
type Plan struct {
	// Default is the default data source, nil for the exporter of the install.
	Default *Target
	// Nodes are the data sources of the nodes that send to another one than the default.
	Nodes map[string]Target
}

type collectorConfig struct {
	Connectors map[string]routing  `json:"connectors"`
	Exporters  map[string]exporter `json:"exporters,omitempty"`
	Service    struct {
		Pipelines map[string]pipeline `json:"pipelines"`
	} `json:"service"`
}

type routing struct {
	DefaultPipelines []string `json:"default_pipelines"`
	Table            []route  `json:"table"`
}

type route struct {
	Context   string   `json:"context"`
	Condition string   `json:"condition"`
	Pipelines []string `json:"pipelines"`
}

type pipeline struct {
	Receivers []string `json:"receivers"`
	Exporters []string `json:"exporters"`
}

type exporter struct {
	Endpoint            string            `json:"endpoint"`
	Headers             map[string]string `json:"headers,omitempty"`
	TranslationStrategy string            `json:"translation_strategy"`
	DisableScopeInfo    bool              `json:"disable_scope_info"`
	TargetInfo          enabled           `json:"target_info"`
	RetryOnFailure      retry             `json:"retry_on_failure"`
	RemoteWriteQueue    queue             `json:"remote_write_queue"`
}

type enabled struct {
	Enabled bool `json:"enabled"`
}

type retry struct {
	Enabled        bool   `json:"enabled"`
	MaxElapsedTime string `json:"max_elapsed_time"`
}

type queue struct {
	Enabled      bool `json:"enabled"`
	QueueSize    int  `json:"queue_size"`
	NumConsumers int  `json:"num_consumers"`
}

// escape keeps a value from being read as a reference of the Collector.
func escape(v string) string { return strings.ReplaceAll(v, "$", "$$") }

func exporterOf(w datasource.RemoteWrite) exporter {
	e := exporter{
		Endpoint: escape(w.URL), TranslationStrategy: "UnderscoreEscapingWithoutSuffixes", DisableScopeInfo: true,
		RetryOnFailure:   retry{Enabled: true, MaxElapsedTime: retryFor},
		RemoteWriteQueue: queue{Enabled: true, QueueSize: queueSize, NumConsumers: numConsumers},
	}
	if w.Username != "" || w.Password != "" {
		e.Headers = map[string]string{"Authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte(w.Username+":"+w.Password))}
	}
	return e
}

// output is the part of one connector.
type output struct {
	connector, pipeline, suffix, installed string
}

// Render returns the Collector config of plan as JSON, which is YAML. installed names the exporter
// of the install. The same input gives the same bytes. A node whose name could not stand in a
// condition is an error.
func Render(plan Plan, installed string) ([]byte, error) {
	valid := regexp.MustCompile(nodeName)
	targets := map[string]Target{}
	nodes := map[string][]string{}
	for _, node := range slices.Sorted(maps.Keys(plan.Nodes)) {
		if !valid.MatchString(node) {
			return nil, fmt.Errorf("the node %q has no name of a node", node)
		}
		t := plan.Nodes[node]
		targets[t.ID] = t
		nodes[t.ID] = append(nodes[t.ID], node)
	}
	if plan.Default != nil {
		targets[plan.Default.ID] = *plan.Default
	}
	c := collectorConfig{Connectors: map[string]routing{}, Exporters: map[string]exporter{}}
	c.Service.Pipelines = map[string]pipeline{}
	for _, o := range []output{
		{connector: Connector, pipeline: "metrics/", suffix: "", installed: installed},
		{connector: OTLPConnector, pipeline: "metrics/otlp-", suffix: "-otlp", installed: installed + "/otlp"},
	} {
		add := func(name, exporterName string) string {
			c.Service.Pipelines[name] = pipeline{Receivers: []string{o.connector}, Exporters: []string{exporterName}}
			return name
		}
		exporterName := func(t Target) string {
			name := "prometheus_remote_write/ds-" + t.ID + o.suffix
			c.Exporters[name] = exporterOf(t.RemoteWrite)
			return name
		}
		fallback := o.installed
		if plan.Default != nil {
			fallback = exporterName(*plan.Default)
		}
		r := routing{DefaultPipelines: []string{add(o.pipeline+"default", fallback)}}
		for _, id := range slices.Sorted(maps.Keys(nodes)) {
			conditions := make([]string, len(nodes[id]))
			for i, node := range nodes[id] {
				conditions[i] = ownNode + ` == "` + node + `"`
			}
			r.Table = append(r.Table, route{
				Context: "resource", Condition: strings.Join(conditions, " or "),
				Pipelines: []string{add(o.pipeline+"ds-"+id, exporterName(targets[id]))},
			})
		}
		// The connector takes no empty table. No node has an empty name.
		if len(r.Table) == 0 {
			r.Table = []route{{Context: "resource", Condition: ownNode + ` == ""`, Pipelines: r.DefaultPipelines}}
		}
		c.Connectors[o.connector] = r
	}
	raw, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode the Collector config: %w", err)
	}
	return append(raw, '\n'), nil
}
