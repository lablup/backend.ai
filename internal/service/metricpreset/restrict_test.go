package metricpresetservice_test

import (
	"strings"
	"testing"

	"github.com/prometheus/prometheus/promql/parser"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metricpreset"
	metricpresetservice "github.com/lablup/backend.ai/internal/service/metricpreset"
)

const project = "0194f3a2-0000-7000-8000-000000000001"

func TestRestrictAddsTheConditionToTheSelectors(t *testing.T) {
	m := []metricpreset.Matcher{{Name: "backendai_project_id", Value: project}}
	got, err := metricpresetservice.Restrict(`sum(rate(m{a="1"}[5m])) by (x)`, m)
	if err != nil {
		t.Fatal(err)
	}
	want := `sum by (x) (rate(m{a="1",backendai_project_id="` + project + `"}[5m]))`
	if got != want {
		t.Errorf("query = %s, want %s", got, want)
	}
}

// Every series selector gets the condition, whatever the template wrote of `${{labels}}`.
func TestRestrictReachesEverySelector(t *testing.T) {
	m := []metricpreset.Matcher{{Name: "backendai_project_id", Value: project}}
	cases := map[string]string{
		"no labels placeholder":  `up`,
		"two selectors":          `sum(a{x="1"}) / sum(b)`,
		"only one has labels":    `sum(a{x="1"}) / on() group_left sum(b{y="2"})`,
		"range":                  `rate(a[5m])`,
		"subquery":               `max_over_time(rate(a[1m])[10m:1m])`,
		"offset":                 `a offset 5m`,
		"name matcher":           `{__name__=~"a|b"}`,
		"or":                     `a{x="1"} or {__name__=~".+"}`,
		"unless":                 `a unless b`,
		"nested function":        `label_replace(sum by (x) (a), "z", "$1", "x", "(.*)")`,
		"scalar and vector":      `scalar(sum(a)) * on() group_left() b`,
		"another project's id":   `a{backendai_project_id="other"}`,
		"regex on the same name": `a{backendai_project_id=~".+"}`,
		"at modifier":            `a @ end()`,
		"parameter of topk":      `topk(scalar(b), a)`,
	}
	for name, expr := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := metricpresetservice.Restrict(expr, m)
			if err != nil {
				t.Fatal(err)
			}
			tree, err := parser.NewParser(parser.Options{}).ParseExpr(got)
			if err != nil {
				t.Fatalf("the result %q does not parse: %v", got, err)
			}
			selectors := 0
			parser.Inspect(tree, func(n parser.Node, _ []parser.Node) error {
				vs, ok := n.(*parser.VectorSelector)
				if !ok {
					return nil
				}
				selectors++
				found := false
				for _, lm := range vs.LabelMatchers {
					if lm.Name == "backendai_project_id" && lm.Value == project {
						found = true
					}
				}
				if !found {
					t.Errorf("a selector of %q has no condition: %v", got, vs.LabelMatchers)
				}
				return nil
			})
			if selectors == 0 {
				t.Errorf("%q has no selector", expr)
			}
		})
	}
}

// A condition already there stays: the series must satisfy both, so the id of another entity
// gives an empty result.
func TestRestrictKeepsTheConditionThatIsThere(t *testing.T) {
	m := []metricpreset.Matcher{{Name: "backendai_project_id", Value: project}}
	got, err := metricpresetservice.Restrict(`a{backendai_project_id="other"}`, m)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`backendai_project_id="other"`, `backendai_project_id="` + project + `"`} {
		if !strings.Contains(got, want) {
			t.Errorf("query = %s, want the condition %s", got, want)
		}
	}
}

func TestRestrictAddsAnEmptyValueCondition(t *testing.T) {
	got, err := metricpresetservice.Restrict(`node_cpu_seconds_total`, []metricpreset.Matcher{{Name: "backendai_session_id"}})
	if err != nil || got != `node_cpu_seconds_total{backendai_session_id=""}` {
		t.Errorf("query = %s, %v", got, err)
	}
}

func TestRestrictRefusesWhatDoesNotParse(t *testing.T) {
	for _, expr := range []string{`sum(`, `a{x=}`, `a{,x="1"}`, `{}`, ``} {
		_, err := metricpresetservice.Restrict(expr, nil)
		if k, ok := errcode.KindOf(err); !ok || k != errcode.InvalidInput {
			t.Errorf("%q: err = %v, want InvalidInput", expr, err)
		}
	}
}
