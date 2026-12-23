package metricqueryservice

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/prometheus/common/model"
	"github.com/prometheus/prometheus/model/labels"
	"github.com/prometheus/prometheus/promql/parser"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/metric"
)

const (
	// maxPoints is the most steps of a range query and of its subqueries: Prometheus refuses a
	// range of more than 11000 times its step.
	maxPoints = 11000
	// defaultSubqueryStep is the longest step taken for a subquery that names none.
	defaultSubqueryStep = time.Minute
	// lookbackDelta is how far back an instant selector reads, the default of Prometheus.
	lookbackDelta = 5 * time.Minute
	// maxYear is the last year of a time a query reads.
	maxYear = 9999
)

// The functions whose second argument is the label they write, and those that take the labels
// of the answer from the matchers of their argument.
const (
	funcLabelReplace   = "label_replace"
	funcLabelJoin      = "label_join"
	funcAbsent         = "absent"
	funcAbsentOverTime = "absent_over_time"
)

func (e *Engine) checkTime(kind entity.Type, in metric.Input) error {
	r := in.Range
	if r == nil {
		return nil
	}
	if in.Time != nil {
		return metric.Invalid(kind, "give a time or a time range, not both")
	}
	if r.End.Before(r.Start) {
		return metric.Invalid(kind, "the end of the time range is before its start")
	}
	step, err := model.ParseDuration(r.Step)
	if err != nil || step <= 0 {
		return metric.Invalid(kind, "the step is not a Prometheus duration longer than zero, such as 60s")
	}
	span := r.End.Sub(r.Start)
	if span > e.options.MaxTimeRange {
		return metric.Invalid(kind, fmt.Sprintf("the time range is longer than %s", model.Duration(e.options.MaxTimeRange)))
	}
	if span/time.Duration(step) > maxPoints {
		return metric.Invalid(kind, fmt.Sprintf("the time range holds over %d steps: use a longer step", maxPoints))
	}
	return nil
}

// parsed is a query that passed the checks no scope changes.
type parsed struct {
	// kind is the entity whose metrics are queried, which the errors name.
	kind      entity.Type
	tree      parser.Expr
	selectors []*parser.VectorSelector
	// paths are the nodes above each selector of selectors.
	paths [][]parser.Node
	// absent are the selectors whose equality matchers become labels of the answer.
	absent map[*parser.VectorSelector]bool
}

// parse parses the query with no experimental feature and checks what writes labels and what it
// costs.
func (e *Engine) parse(kind entity.Type, in metric.Input) (parsed, error) {
	var none parsed
	if in.Query == "" || len(in.Query) > e.options.MaxQueryBytes {
		return none, metric.Invalid(kind, fmt.Sprintf("the query has 1 to %d bytes", e.options.MaxQueryBytes))
	}
	tree, err := parser.NewParser(parser.Options{}).ParseExpr(in.Query)
	if err != nil {
		return none, metric.Invalid(kind, "the query is not valid PromQL: "+err.Error())
	}
	step, span := defaultSubqueryStep, time.Duration(0)
	if r := in.Range; r != nil {
		d, err := model.ParseDuration(r.Step)
		if err != nil {
			return none, metric.Invalid(kind, "the step is not a Prometheus duration")
		}
		step, span = min(time.Duration(d), defaultSubqueryStep), r.End.Sub(r.Start)
	}
	out := parsed{kind: kind, tree: tree, absent: map[*parser.VectorSelector]bool{}}
	parser.Inspect(tree, func(n parser.Node, path []parser.Node) error {
		if err != nil {
			return err
		}
		switch node := n.(type) {
		case *parser.VectorSelector:
			out.selectors = append(out.selectors, node)
			out.paths = append(out.paths, slices.Clone(path))
		case *parser.Call:
			err = out.checkCall(node)
		case *parser.AggregateExpr:
			if node.Op == parser.COUNT_VALUES {
				err = checkWritten(kind, node.Param)
			}
		case *parser.MatrixSelector:
			err = e.checkLookback(lookback{kind: kind, path: path, window: node.Range, step: step, span: span})
		case *parser.SubqueryExpr:
			err = e.checkLookback(lookback{kind: kind, path: path, window: node.Range, step: step, span: span, subquery: node})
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
			return checkWritten(p.kind, c.Args[1])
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
func checkWritten(kind entity.Type, arg parser.Expr) error {
	name, ok := unparen(arg).(*parser.StringLiteral)
	if !ok {
		return metric.Invalid(kind, "the label a query writes is a string")
	}
	if strings.HasPrefix(name.Val, metric.LabelPrefix) {
		return metric.Invalid(kind, "a query does not write the label "+name.Val)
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

// lookback is a range selector or a subquery under the nodes of path, in a query of span.
type lookback struct {
	kind     entity.Type
	path     []parser.Node
	window   time.Duration
	step     time.Duration
	span     time.Duration
	subquery *parser.SubqueryExpr
}

// checkLookback adds up the ranges of a node and of the subqueries around it, and counts the
// points of each subquery over the span of the query and the ranges down to it.
func (e *Engine) checkLookback(l lookback) error {
	total := l.window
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
	if total > e.options.MaxLookback || total < 0 {
		return metric.Invalid(l.kind, fmt.Sprintf("the ranges of the query are longer than %s", model.Duration(e.options.MaxLookback)))
	}
	covered := l.span
	for _, sub := range subqueries {
		covered += sub.Range
		step := sub.Step
		if step <= 0 {
			step = l.step
		}
		if covered/step > maxPoints {
			return metric.Invalid(l.kind, fmt.Sprintf("a subquery holds over %d points: use a longer step", maxPoints))
		}
	}
	return nil
}

// period is a span of time from start to end.
type period struct{ start, end time.Time }

// storable reports whether the database takes both ends of the period.
func (p period) storable() bool {
	return p.start.Year() >= 1 && p.end.Year() <= maxYear && p.start.Year() <= maxYear && p.end.Year() >= 1
}

// modifiers are the @ and offset of a selector or a subquery.
type modifiers struct {
	at         *int64
	startOrEnd parser.ItemType
	offset     time.Duration
}

// apply returns the times the node reads when its parent evaluates it over in, in a query over
// whole.
func (m modifiers) apply(in, whole period) period {
	switch {
	case m.at != nil:
		t := time.UnixMilli(*m.at)
		in = period{start: t, end: t}
	case m.startOrEnd == parser.START:
		in = period{start: whole.start, end: whole.start}
	case m.startOrEnd == parser.END:
		in = period{start: whole.end, end: whole.end}
	}
	return period{start: in.start.Add(-m.offset), end: in.end.Add(-m.offset)}
}

// window returns the first and the last time of the samples a query over whole reads.
func (p parsed) window(whole period) period {
	out := whole
	for i, selector := range p.selectors {
		read, back := whole, lookbackDelta
		for _, n := range p.paths[i] {
			switch node := n.(type) {
			case *parser.SubqueryExpr:
				read = modifiers{at: node.Timestamp, startOrEnd: node.StartOrEnd, offset: node.OriginalOffset}.apply(read, whole)
				read.start = read.start.Add(-node.Range)
			case *parser.MatrixSelector:
				back = node.Range
			}
		}
		read = modifiers{at: selector.Timestamp, startOrEnd: selector.StartOrEnd, offset: selector.OriginalOffset}.apply(read, whole)
		read.start = read.start.Add(-back)
		if i == 0 || read.start.Before(out.start) {
			out.start = read.start
		}
		if i == 0 || read.end.After(out.end) {
			out.end = read.end
		}
	}
	return out
}

// restrict checks the `backendai_` matchers of the query against the conditions, adds each
// condition to every series selector and returns the query printed from the tree, which is the
// text the metric store gets. A matcher of the query on a label the server does not fix to one
// value stays beside the condition. maxBytes is the longest text.
func (p parsed) restrict(conditions []metric.Condition, maxBytes int) (string, error) {
	added := make([]*labels.Matcher, len(conditions))
	for i, c := range conditions {
		m, err := labels.NewMatcher(matchType(c.Operator), c.Label, c.Value)
		if err != nil {
			return "", metric.Invalid(p.kind, "the label "+c.Label+" is not a condition")
		}
		added[i] = m
	}
	tooLong := metric.Invalid(p.kind, fmt.Sprintf(
		"the query with the conditions of the scope is over %d bytes: query a smaller scope or fewer series selectors", maxBytes))
	length := 0
	for i, selector := range p.selectors {
		for _, have := range selector.LabelMatchers {
			if !strings.HasPrefix(have.Name, metric.LabelPrefix) {
				continue
			}
			set, same, fixed := false, false, false
			for _, c := range added {
				if c.Name != have.Name {
					continue
				}
				set = true
				same = same || (c.Type == have.Type && c.Value == have.Value)
				fixed = fixed || c.Type == labels.MatchEqual
			}
			switch {
			case fixed && !same:
				return "", metric.Invalid(p.kind, "the condition on "+have.Name+" is not the one of the scope")
			case p.absent[p.selectors[i]] && have.Type == labels.MatchEqual && (!set || !same):
				return "", metric.Invalid(p.kind, "absent does not take a value of "+have.Name)
			}
		}
		for _, c := range added {
			text := c.String()
			if slices.ContainsFunc(selector.LabelMatchers, func(have *labels.Matcher) bool { return have.String() == text }) {
				continue
			}
			selector.LabelMatchers = append(selector.LabelMatchers, c)
			// The text is not printed once the added conditions alone are over the limit.
			if length += len(text); length > maxBytes {
				return "", tooLong
			}
		}
	}
	out := p.tree.String()
	if len(out) > maxBytes {
		return "", tooLong
	}
	return out, nil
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
