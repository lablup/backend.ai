package metricpresetservice_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/prometheus/prometheus/model/labels"
	"github.com/prometheus/prometheus/promql/parser"
	"go.yaml.in/yaml/v3"

	"github.com/lablup/backend.ai/internal/domain/metricpreset"
	metricpresetservice "github.com/lablup/backend.ai/internal/service/metricpreset"
)

type seedPreset struct {
	ID         string  `yaml:"id"`
	Name       string  `yaml:"name"`
	MetricName string  `yaml:"metric_name"`
	Template   string  `yaml:"query_template"`
	Window     *string `yaml:"time_window"`
}

// readPresets reads the presets of the metric_preset seed files of dir by id.
func readPresets(t *testing.T, dir string) map[string]seedPreset {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]seedPreset{}
	for _, name := range files {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		var file struct {
			Items []seedPreset `yaml:"items"`
		}
		if err := yaml.Unmarshal(data, &file); err != nil {
			t.Fatal(err)
		}
		for _, p := range file.Items {
			out[p.ID] = p
		}
	}
	return out
}

// runBefore0086 is the query a run of a template with variables sent for matchers: the run gave
// no group label and the server default window was 5m.
func runBefore0086(t *testing.T, p seedPreset, matchers []metricpreset.Matcher) string {
	t.Helper()
	conditions := make([]string, len(matchers))
	for i, m := range matchers {
		conditions[i] = m.Name + `="` + m.Value + `"`
	}
	window := "5m"
	if p.Window != nil {
		window = *p.Window
	}
	return strings.NewReplacer(
		"${{labels}}", strings.Join(conditions, ","), "${{window}}", window, "${{group_by}}", "",
	).Replace(p.Template)
}

// meaning is a query with the conditions of every selector in one order.
func meaning(t *testing.T, expr string, matchers []metricpreset.Matcher) string {
	t.Helper()
	restricted, err := metricpresetservice.Restrict(expr, matchers)
	if err != nil {
		t.Fatalf("%s: %v", expr, err)
	}
	tree, err := parser.NewParser(parser.Options{}).ParseExpr(restricted)
	if err != nil {
		t.Fatal(err)
	}
	parser.Inspect(tree, func(n parser.Node, _ []parser.Node) error {
		if s, ok := n.(*parser.VectorSelector); ok {
			slices.SortFunc(s.LabelMatchers, func(a, b *labels.Matcher) int { return strings.Compare(a.String(), b.String()) })
		}
		return nil
	})
	return tree.String()
}

// Every seed preset keeps its id and metric name, and its template without variables sends the
// metric store a query of the same meaning, with the conditions of a deployment and of a filter.
func TestSeedPresetsKeepTheirMeaningWithoutVariables(t *testing.T) {
	before := readPresets(t, "testdata/before_0086")
	after := readPresets(t, "../../../seeds/manager/metric_preset")
	if len(before) == 0 {
		t.Fatal("no preset of before")
	}
	matchers := []metricpreset.Matcher{
		{Name: metricpreset.LabelDeployment, Value: "0192a1b2-0000-7000-8000-000000000001"},
		{Name: "backendai_agent_id", Value: "i-local"},
	}
	for id, old := range before {
		now, ok := after[id]
		if !ok || now.MetricName != old.MetricName {
			t.Errorf("%s: the id or the metric name changed: %+v", old.Name, now)
			continue
		}
		got, want := meaning(t, now.Template, matchers), meaning(t, runBefore0086(t, old, matchers), matchers)
		if got != want {
			t.Errorf("%s:\n got %s\nwant %s", old.Name, got, want)
		}
	}
}

// Every seed preset is PromQL, and the node presets leave the conditions on backendai labels to
// the server.
func TestSeedPresetsArePromQL(t *testing.T) {
	for _, p := range readPresets(t, "../../../seeds/manager/metric_preset") {
		if err := (metricpresetservice.Parser{}).CheckQuery(p.Template); err != nil {
			t.Errorf("%s: %v", p.Name, err)
			continue
		}
		if !strings.HasPrefix(p.MetricName, "node_") {
			continue
		}
		tree, err := parser.NewParser(parser.Options{}).ParseExpr(p.Template)
		if err != nil {
			t.Fatal(err)
		}
		parser.Inspect(tree, func(n parser.Node, _ []parser.Node) error {
			if s, ok := n.(*parser.VectorSelector); ok {
				for _, m := range s.LabelMatchers {
					if strings.HasPrefix(m.Name, "backendai_") {
						t.Errorf("%s: a condition on %s", p.Name, m.Name)
					}
				}
			}
			return nil
		})
	}
}
