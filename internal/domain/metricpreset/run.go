package metricpreset

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// The label every series of a session or a node metric has, one per kind of scope.
const (
	LabelDomain        = "backendai_domain_id"
	LabelProject       = "backendai_project_id"
	LabelResourceGroup = "backendai_resource_group_id"
	LabelUser          = "backendai_user_id"
	LabelDeployment    = "backendai_deployment_id"
	LabelSession       = "backendai_session_id"
	LabelKernel        = "backendai_kernel_id"
	LabelAgent         = "backendai_agent_id"
)

// The entity types only the permission of a run reads: they have READ and no row.
const (
	SessionMetricType entity.Type = "session_metric"
	AgentMetricType   entity.Type = "agent_metric"
)

// MaxLabelNameLength is the longest label name or group label name of a run.
const MaxLabelNameLength = 256

// ScopeKind is the kind of the entity whose metrics a run reads.
type ScopeKind string

// The kinds of scope.
const (
	ScopeSession       ScopeKind = "session"
	ScopeDeployment    ScopeKind = "deployment"
	ScopeUser          ScopeKind = "user"
	ScopeProject       ScopeKind = "project"
	ScopeDomain        ScopeKind = "domain"
	ScopeAgent         ScopeKind = "agent"
	ScopeResourceGroup ScopeKind = "resource_group"
)

// Scope is the one entity whose metrics a run reads: the kind and the UUID of the entity.
type Scope struct {
	Kind ScopeKind
	ID   uuid.UUID
}

// Label is the name of the label the series of the scope carry.
func (s Scope) Label() string {
	switch s.Kind {
	case ScopeSession:
		return LabelSession
	case ScopeDeployment:
		return LabelDeployment
	case ScopeUser:
		return LabelUser
	case ScopeProject:
		return LabelProject
	case ScopeDomain:
		return LabelDomain
	case ScopeAgent:
		return LabelAgent
	case ScopeResourceGroup:
		return LabelResourceGroup
	}
	return ""
}

// Runtime is the entity of the scope in the permission graph.
func (s Scope) Runtime() entity.RuntimeID {
	return entity.RuntimeID{Type: entity.Type(s.Kind), UUID: s.ID}
}

// Matcher is a condition `Name="Value"` the server adds to every series selector of a query.
type Matcher struct {
	Name  string
	Value string
}

// Access is what a run needs: the requirement the acting user must pass and the conditions the
// server adds to every series selector of the query.
type Access struct {
	Requirement rbac.Requirement
	Matchers    []Matcher
}

// LabelFilter is a label a run filters by.
type LabelFilter struct {
	Key   string
	Value string
}

// TimeRange is the range of a range query.
type TimeRange struct {
	Start time.Time
	End   time.Time
	Step  string
}

// ExecuteInput is the input of a run. A nil TimeRange is a query at one time.
type ExecuteInput struct {
	TimeRange    *TimeRange
	FilterLabels []LabelFilter
	GroupLabels  []string
	TimeWindow   *string
}

// PreviewInput is the input of a run of a template that is not stored.
type PreviewInput struct {
	QueryTemplate string
	Run           ExecuteInput
}

// Point is one value of a series.
type Point struct {
	Timestamp float64
	Value     string
}

// Series is one series of a result.
type Series struct {
	Metric []LabelFilter
	Values []Point
}

// Result is what the metric store answered.
type Result struct {
	Status     string
	ResultType string
	Result     []Series
}

// Plan is a run before the query is parsed: the template filled in, the conditions the server
// adds to every series selector and the range.
type Plan struct {
	Expr     string
	Matchers []Matcher
	Range    *TimeRange
}

func invalidRun(msg string) error { return invalid(errcode.Read, msg) }

func readOperation(t entity.Type, action string) rbac.Operation {
	return rbac.Operation{EntityType: t, Permission: rbac.PermissionRead, ActionName: action, CodeOperation: errcode.Read}
}

// ScopedAccess is what a run for one scope needs. A session preset reads the sessions of the
// scope and an agent preset the node metrics of the scope; any other pair, and a preset with no
// target type, is InvalidInput.
func (p MetricPreset) ScopedAccess(scope Scope) (Access, error) {
	if p.TargetType == nil {
		return Access{}, invalidRun("the preset has no target type: only the run over the whole system reads it")
	}
	if scope.Label() == "" {
		return Access{}, invalidRun(fmt.Sprintf("%q is not a kind of scope", string(scope.Kind)))
	}
	matcher := Matcher{Name: scope.Label(), Value: scope.ID.String()}
	switch *p.TargetType {
	case TargetSession:
		return sessionAccess(scope, matcher), nil
	case TargetAgent:
		return agentAccess(scope, matcher)
	}
	return Access{}, invalidRun(fmt.Sprintf("%q is not a target type", string(*p.TargetType)))
}

// sessionAccess: a session or a deployment is read as the entity, the user, project and domain
// need the READ of the session metrics in the scope, and the agent and the resource group the
// global one (a role of a project linked to a resource group applies there, so the scope READ
// would show the sessions of other projects).
func sessionAccess(scope Scope, matcher Matcher) Access {
	a := Access{Matchers: []Matcher{matcher}}
	metrics := readOperation(SessionMetricType, "read_session_metrics")
	switch scope.Kind {
	case ScopeSession:
		a.Requirement = rbac.SingleRequirement{Op: rbac.SingleOp{Operation: readOperation(entity.SessionKind{}.Type(), "read_session_metrics_of_session")}, ID: scope.Runtime()}
	case ScopeDeployment:
		a.Requirement = rbac.SingleRequirement{Op: rbac.SingleOp{Operation: readOperation(entity.DeploymentKind{}.Type(), "read_session_metrics_of_deployment")}, ID: scope.Runtime()}
	case ScopeUser, ScopeProject, ScopeDomain:
		a.Requirement = rbac.ScopeRequirement{Op: rbac.ScopeOp{Operation: metrics}, Scopes: []entity.RuntimeID{scope.Runtime()}}
	case ScopeAgent, ScopeResourceGroup:
		a.Requirement = rbac.GlobalRequirement{Op: rbac.GlobalOp{Operation: metrics}}
	}
	return a
}

// agentAccess: the node metrics are read in the agent and the resource group only. Every series
// condition also gets `backendai_session_id=""`, so a container that exports a metric of the
// same name as a node metric is not read.
func agentAccess(scope Scope, matcher Matcher) (Access, error) {
	switch scope.Kind {
	case ScopeAgent, ScopeResourceGroup:
		return Access{
			Requirement: rbac.ScopeRequirement{
				Op:     rbac.ScopeOp{Operation: readOperation(AgentMetricType, "read_agent_metrics")},
				Scopes: []entity.RuntimeID{scope.Runtime()},
			},
			Matchers: []Matcher{matcher, noSessionMatcher()},
		}, nil
	case ScopeSession, ScopeDeployment, ScopeUser, ScopeProject, ScopeDomain:
	}
	return Access{}, invalidRun(fmt.Sprintf("the node metrics are not read for a %s: use an agent or a resource group", string(scope.Kind)))
}

func noSessionMatcher() Matcher { return Matcher{Name: LabelSession} }

// GlobalAccess is what the run over the whole system needs: the global READ of the session
// metrics, of the node metrics, or of the metric presets for a preset with no target type. A
// node preset and one with no target type read only series with no session.
func (p MetricPreset) GlobalAccess() Access {
	noTarget := Access{Requirement: rbac.GlobalRequirement{Op: SearchOperation()}, Matchers: []Matcher{noSessionMatcher()}}
	if p.TargetType == nil {
		return noTarget
	}
	switch *p.TargetType {
	case TargetSession:
		return Access{Requirement: rbac.GlobalRequirement{Op: rbac.GlobalOp{Operation: readOperation(SessionMetricType, "read_session_metrics")}}}
	case TargetAgent:
		return Access{
			Requirement: rbac.GlobalRequirement{Op: rbac.GlobalOp{Operation: readOperation(AgentMetricType, "read_agent_metrics")}},
			Matchers:    []Matcher{noSessionMatcher()},
		}
	}
	return noTarget
}

// PreviewAccess is what the run of a template that is not stored needs: the global CREATE of the
// presets.
func PreviewAccess() Access {
	return Access{Requirement: rbac.GlobalRequirement{Op: CreateOperation()}}
}

// source is the part of a preset a run reads: the template and what a request may name.
type source struct {
	template     string
	filterLabels []string
	groupLabels  []string
	timeWindow   *string
}

// PlanRun fills in the template of the preset for in: `${{labels}}` holds the conditions of the
// access, then the labels of the request. The request names only the labels the
// preset allows (any, when its list is empty) and none the server sets. The window is the
// request's, the preset's, or defaultWindow.
func (p MetricPreset) PlanRun(a Access, in ExecuteInput, defaultWindow string) (Plan, error) {
	return plan(source{template: p.QueryTemplate, filterLabels: p.FilterLabels, groupLabels: p.GroupLabels, timeWindow: p.TimeWindow}, a, in, defaultWindow)
}

// PlanPreview fills in a template that is not stored. It checks the template as a create does
// and allows any label.
func PlanPreview(a Access, in PreviewInput, defaultWindow string) (Plan, error) {
	if err := CheckTemplate(errcode.Read, in.QueryTemplate); err != nil {
		return Plan{}, err
	}
	return plan(source{template: in.QueryTemplate}, a, in.Run, defaultWindow)
}

func plan(src source, a Access, in ExecuteInput, defaultWindow string) (Plan, error) {
	if err := in.validate(); err != nil {
		return Plan{}, err
	}
	for _, f := range in.FilterLabels {
		if len(src.filterLabels) > 0 && !slices.Contains(src.filterLabels, f.Key) {
			return Plan{}, invalidRun(fmt.Sprintf("the preset does not filter by the label %q", f.Key))
		}
		for _, m := range a.Matchers {
			if f.Key == m.Name {
				return Plan{}, invalidRun(fmt.Sprintf("the label %q is set by the server", f.Key))
			}
		}
	}
	for _, g := range in.GroupLabels {
		if len(src.groupLabels) > 0 && !slices.Contains(src.groupLabels, g) {
			return Plan{}, invalidRun(fmt.Sprintf("the preset does not group by the label %q", g))
		}
	}
	window := defaultWindow
	switch {
	case in.TimeWindow != nil:
		window = *in.TimeWindow
	case src.timeWindow != nil:
		window = *src.timeWindow
	}
	return Plan{
		Expr:     fill(src.template, append(slices.Clone(a.Matchers), filterMatchers(in.FilterLabels)...), window, in.GroupLabels),
		Matchers: slices.Clone(a.Matchers),
		Range:    in.TimeRange,
	}, nil
}

func filterMatchers(filter []LabelFilter) []Matcher {
	out := make([]Matcher, len(filter))
	for i, f := range filter {
		out[i] = Matcher{Name: f.Key, Value: f.Value}
	}
	return out
}

// labelNamePattern is the name of a label of a series.
const labelNamePattern = `^[a-zA-Z_][a-zA-Z0-9_]*$`

func (in ExecuteInput) validate() error {
	names := regexp.MustCompile(labelNamePattern)
	for _, f := range in.FilterLabels {
		if err := checkLabelName(names, f.Key); err != nil {
			return err
		}
	}
	for _, g := range in.GroupLabels {
		if err := checkLabelName(names, g); err != nil {
			return err
		}
	}
	if in.TimeWindow != nil {
		if err := checkTimeWindow(errcode.Read, *in.TimeWindow); err != nil {
			return err
		}
	}
	if r := in.TimeRange; r != nil {
		return r.validate()
	}
	return nil
}

func checkLabelName(names *regexp.Regexp, name string) error {
	if n := utf8.RuneCountInString(name); n > MaxLabelNameLength || !names.MatchString(name) {
		return invalidRun(fmt.Sprintf("%q is not a label name", name))
	}
	return nil
}

func (r TimeRange) validate() error {
	if r.End.Before(r.Start) {
		return invalidRun("the end of the time range is before its start")
	}
	if err := checkTimeWindow(errcode.Read, r.Step); err != nil {
		return invalidRun(fmt.Sprintf("the step %q is not a Prometheus duration such as 60s", r.Step))
	}
	step := durationSeconds(r.Step)
	if step <= 0 {
		return invalidRun("the step must be longer than zero")
	}
	// The seconds come from Unix(), not Sub: a Duration holds 292 years at most.
	span := float64(r.End.Unix()-r.Start.Unix()) + float64(r.End.Nanosecond()-r.Start.Nanosecond())/float64(time.Second)
	if steps := span / step; steps > MaxRangePoints {
		return invalidRun(fmt.Sprintf("the time range is %.0f steps, over the %d a query holds; use a longer step", steps, MaxRangePoints))
	}
	return nil
}

// MaxRangePoints is the most steps of a range query: Prometheus refuses a range of more than
// 11000 times its step.
const MaxRangePoints = 11000

// durationSeconds is the length in seconds of a duration that matches windowPattern.
func durationSeconds(d string) float64 {
	total := 0.0
	for _, m := range regexp.MustCompile(`([0-9]+)(ms|s|m|h|d|w|y)`).FindAllStringSubmatch(d, -1) {
		n, err := strconv.ParseFloat(m[1], 64)
		if err != nil {
			return 0
		}
		total += n * unitSeconds(m[2])
	}
	return total
}

func unitSeconds(unit string) float64 {
	switch unit {
	case "ms":
		return 0.001
	case "s":
		return 1
	case "m":
		return 60
	case "h":
		return 3600
	case "d":
		return 86400
	case "w":
		return 7 * 86400
	default:
		return 365 * 86400
	}
}

// fillPattern is a `${{ }}` placeholder and the comma that may follow it.
const fillPattern = `\$\{\{([^{}]*)\}\}(\s*,)?`

// fill puts the labels, the window and the group labels in the placeholders of the template. It
// reads the template once, so a value that holds `${{` is not filled in again. `${{labels}}` with
// no label is left out together with the comma after it, so `{${{labels}},a="b"}` is a selector.
func fill(template string, labels []Matcher, window string, group []string) string {
	matchers := make([]string, len(labels))
	for i, l := range labels {
		matchers[i] = l.Name + `="` + escapeLabelValue(l.Value) + `"`
	}
	labelText := strings.Join(matchers, ",")
	names := slices.Clone(group)
	slices.Sort(names)
	names = slices.Compact(names)
	groupText := strings.Join(names, ",")

	var b strings.Builder
	last := 0
	for _, m := range regexp.MustCompile(fillPattern).FindAllStringSubmatchIndex(template, -1) {
		b.WriteString(template[last:m[0]])
		last = m[1]
		comma := ""
		if m[4] >= 0 {
			comma = template[m[4]:m[5]]
		}
		switch strings.TrimSpace(template[m[2]:m[3]]) {
		case placeholderLabels:
			if labelText != "" {
				b.WriteString(labelText + comma)
			}
		case placeholderWindow:
			b.WriteString(window + comma)
		case placeholderGroupBy:
			b.WriteString(groupText + comma)
		default:
			b.WriteString(template[m[0]:m[1]])
		}
	}
	b.WriteString(template[last:])
	return b.String()
}

// escapeLabelValue escapes what a PromQL string literal does not take: the backslash, the double
// quote and a line break.
func escapeLabelValue(v string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\r", `\r`).Replace(v)
}
