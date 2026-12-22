package sessionmetricservice

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/prometheus/common/model"
	"github.com/prometheus/prometheus/model/labels"
	"github.com/prometheus/prometheus/promql/parser"

	"github.com/lablup/backend.ai/internal/domain/metric"
	"github.com/lablup/backend.ai/internal/domain/sessionmetric"
)

const (
	// maxPoints is the most steps of a range query and of its subqueries: Prometheus refuses a
	// range of more than 11000 times its step.
	maxPoints = 11000
	// defaultSubqueryStep is the step of a subquery that names none in a query at one time.
	defaultSubqueryStep = time.Minute
)

// The functions whose second argument is the label they write, and those that take the labels
// of the answer from the matchers of their argument.
const (
	funcLabelReplace   = "label_replace"
	funcLabelJoin      = "label_join"
	funcAbsent         = "absent"
	funcAbsentOverTime = "absent_over_time"
)

func (s *Service) checkTime(in sessionmetric.Input) error {
	r := in.Range
	if r == nil {
		return nil
	}
	if in.Time != nil {
		return sessionmetric.Invalid("give a time or a time range, not both")
	}
	if r.End.Before(r.Start) {
		return sessionmetric.Invalid("the end of the time range is before its start")
	}
	step, err := model.ParseDuration(r.Step)
	if err != nil || step <= 0 {
		return sessionmetric.Invalid("the step is not a Prometheus duration longer than zero, such as 60s")
	}
	span := r.End.Sub(r.Start)
	if span > s.options.MaxTimeRange {
		return sessionmetric.Invalid(fmt.Sprintf("the time range is longer than %s", model.Duration(s.options.MaxTimeRange)))
	}
	if span/time.Duration(step) > maxPoints {
		return sessionmetric.Invalid(fmt.Sprintf("the time range holds over %d steps: use a longer step", maxPoints))
	}
	return nil
}

// parsed is a query that passed the checks no scope changes.
type parsed struct {
	tree      parser.Expr
	selectors []*parser.VectorSelector
	// absent are the selectors whose equality matchers become labels of the answer.
	absent map[*parser.VectorSelector]bool
}

// parse parses the query with no experimental feature and checks what writes labels and what it
// costs.
func (s *Service) parse(in sessionmetric.Input) (parsed, error) {
	var none parsed
	if in.Query == "" || len(in.Query) > s.options.MaxQueryBytes {
		return none, sessionmetric.Invalid(fmt.Sprintf("the query has 1 to %d bytes", s.options.MaxQueryBytes))
	}
	tree, err := parser.NewParser(parser.Options{}).ParseExpr(in.Query)
	if err != nil {
		return none, sessionmetric.Invalid("the query is not valid PromQL: " + err.Error())
	}
	step := defaultSubqueryStep
	if in.Range != nil {
		d, err := model.ParseDuration(in.Range.Step)
		if err != nil {
			return none, sessionmetric.Invalid("the step is not a Prometheus duration")
		}
		step = time.Duration(d)
	}
	out := parsed{tree: tree, absent: map[*parser.VectorSelector]bool{}}
	parser.Inspect(tree, func(n parser.Node, path []parser.Node) error {
		if err != nil {
			return err
		}
		switch node := n.(type) {
		case *parser.VectorSelector:
			out.selectors = append(out.selectors, node)
		case *parser.Call:
			err = out.checkCall(node)
		case *parser.AggregateExpr:
			if node.Op == parser.COUNT_VALUES {
				err = checkWritten(node.Param)
			}
		case *parser.MatrixSelector:
			err = s.checkLookback(lookback{path: path, window: node.Range, step: step})
		case *parser.SubqueryExpr:
			err = s.checkLookback(lookback{path: path, window: node.Range, step: step, subquery: node})
		}
		return err
	})
	if err != nil {
		return none, err
	}
	return out, nil
}

func (p *parsed) checkCall(c *parser.Call) error {
	switch c.Func.Name {
	case funcLabelReplace, funcLabelJoin:
		if len(c.Args) > 1 {
			return checkWritten(c.Args[1])
		}
	case funcAbsent, funcAbsentOverTime:
		if len(c.Args) == 0 {
			return nil
		}
		switch arg := unparen(c.Args[0]).(type) {
		case *parser.VectorSelector:
			p.absent[arg] = true
		case *parser.MatrixSelector:
			if selector, ok := arg.VectorSelector.(*parser.VectorSelector); ok {
				p.absent[selector] = true
			}
		}
	}
	return nil
}

// checkWritten refuses a label argument that is not a literal or names a label of the server.
func checkWritten(arg parser.Expr) error {
	name, ok := unparen(arg).(*parser.StringLiteral)
	if !ok {
		return sessionmetric.Invalid("the label a query writes is a string")
	}
	if strings.HasPrefix(name.Val, metric.LabelPrefix) {
		return sessionmetric.Invalid("a query does not write the label " + name.Val)
	}
	return nil
}

func unparen(e parser.Expr) parser.Expr {
	for {
		p, ok := e.(*parser.ParenExpr)
		if !ok {
			return e
		}
		e = p.Expr
	}
}

// lookback is a range selector or a subquery under the nodes of path.
type lookback struct {
	path     []parser.Node
	window   time.Duration
	step     time.Duration
	subquery *parser.SubqueryExpr
}

// checkLookback adds up the ranges of a node and of the subqueries around it, and multiplies the
// points of the subqueries.
func (s *Service) checkLookback(l lookback) error {
	total := l.window
	points := int64(1)
	var subqueries []*parser.SubqueryExpr
	for _, n := range l.path {
		if sub, ok := n.(*parser.SubqueryExpr); ok {
			subqueries = append(subqueries, sub)
			total += sub.Range
		}
	}
	if l.subquery != nil {
		subqueries = append(subqueries, l.subquery)
	}
	if total > s.options.MaxLookback || total < 0 {
		return sessionmetric.Invalid(fmt.Sprintf("the ranges of the query are longer than %s", model.Duration(s.options.MaxLookback)))
	}
	for _, sub := range subqueries {
		step := sub.Step
		if step <= 0 {
			step = l.step
		}
		points *= max(int64(sub.Range/step), 1)
		if points > maxPoints {
			return sessionmetric.Invalid(fmt.Sprintf("the subqueries hold over %d points: use a longer step", maxPoints))
		}
	}
	return nil
}

// restrict checks the `backendai_` matchers of the query against the conditions, adds each
// condition to every series selector and returns the query printed from the tree, which is the
// text the metric store gets.
func (p parsed) restrict(conditions []metric.Condition, grant sessionmetric.Grant) (string, error) {
	added := make([]*labels.Matcher, len(conditions))
	for i, c := range conditions {
		m, err := labels.NewMatcher(matchType(c.Operator), c.Label, c.Value)
		if err != nil {
			return "", sessionmetric.Invalid("the label " + c.Label + " is not a condition")
		}
		added[i] = m
	}
	listed := make(map[string]bool, len(grant.Sessions))
	for _, id := range grant.Sessions {
		listed[id.UUID().String()] = true
	}
	for _, selector := range p.selectors {
		for _, have := range selector.LabelMatchers {
			if !strings.HasPrefix(have.Name, metric.LabelPrefix) {
				continue
			}
			set, same := false, false
			for _, c := range added {
				if c.Name != have.Name {
					continue
				}
				set = true
				same = same || (c.Type == have.Type && c.Value == have.Value)
			}
			narrows := grant.Partial && have.Name == metric.LabelSession && have.Type == labels.MatchEqual && listed[have.Value]
			switch {
			case set && !same && !narrows:
				return "", sessionmetric.Invalid("the condition on " + have.Name + " is not the one of the scope")
			case !set && p.absent[selector] && have.Type == labels.MatchEqual:
				return "", sessionmetric.Invalid("absent does not take a value of " + have.Name)
			}
		}
		for _, c := range added {
			if !slices.ContainsFunc(selector.LabelMatchers, func(have *labels.Matcher) bool { return have.String() == c.String() }) {
				selector.LabelMatchers = append(selector.LabelMatchers, c)
			}
		}
	}
	return p.tree.String(), nil
}

func matchType(op metric.Operator) labels.MatchType {
	switch op {
	case metric.Equal:
		return labels.MatchEqual
	case metric.NotEqual:
		return labels.MatchNotEqual
	case metric.Regexp:
		return labels.MatchRegexp
	}
	return labels.MatchEqual
}
