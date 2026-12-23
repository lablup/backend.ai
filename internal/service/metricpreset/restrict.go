package metricpresetservice

import (
	"slices"

	"github.com/prometheus/prometheus/model/labels"
	"github.com/prometheus/prometheus/promql/parser"

	"github.com/lablup/backend.ai/internal/domain/metricpreset"
)

// Restrict parses the PromQL and adds each matcher, as an equality condition, to every series
// selector of the query, every one of them. A condition
// that is already there stays, so the series must satisfy both; the same one is not added twice.
// It returns the query printed from the parsed tree, which is the text the metric store gets. A
// query that does not parse is InvalidInput and does not run.
func Restrict(expr string, matchers []metricpreset.Matcher) (string, error) {
	tree, err := parser.NewParser(parser.Options{}).ParseExpr(expr)
	if err != nil {
		return "", invalid("the query is not valid PromQL: " + err.Error())
	}
	conditions := make([]*labels.Matcher, len(matchers))
	for i, m := range matchers {
		conditions[i], err = labels.NewMatcher(labels.MatchEqual, m.Name, m.Value)
		if err != nil {
			return "", invalid("the label " + m.Name + " is not a condition: " + err.Error())
		}
	}
	parser.Inspect(tree, func(n parser.Node, _ []parser.Node) error {
		selector, ok := n.(*parser.VectorSelector)
		if !ok {
			return nil
		}
		for _, c := range conditions {
			if !slices.ContainsFunc(selector.LabelMatchers, func(have *labels.Matcher) bool { return have.String() == c.String() }) {
				selector.LabelMatchers = append(selector.LabelMatchers, c)
			}
		}
		return nil
	})
	return tree.String(), nil
}

// Parser checks the query of a template. The store of the metric preset takes it.
type Parser struct{}

// CheckQuery refuses a text that is not PromQL.
func (Parser) CheckQuery(expr string) error {
	_, err := parser.NewParser(parser.Options{}).ParseExpr(expr)
	return err
}
