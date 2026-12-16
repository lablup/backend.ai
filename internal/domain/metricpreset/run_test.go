package metricpreset_test

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metricpreset"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

func presetOf(target *metricpreset.TargetType) metricpreset.MetricPreset {
	return metricpreset.MetricPreset{
		ID: entity.NewID[entity.MetricPresetKind](uuid.Must(uuid.NewV7())), Name: "p", MetricName: "m",
		QueryTemplate: `sum(rate(m{${{labels}}}[${{window}}])) by (${{group_by}})`,
		TargetType:    target, FilterLabels: []string{}, GroupLabels: []string{},
	}
}

func targetOf(t metricpreset.TargetType) *metricpreset.TargetType { return &t }

func scopeOf(kind metricpreset.ScopeKind) metricpreset.Scope {
	return metricpreset.Scope{Kind: kind, ID: uuid.Must(uuid.NewV7())}
}

// requirementName tells the form of a requirement and the entity type it asks the bit on.
func requirementName(t *testing.T, r rbac.Requirement) string {
	t.Helper()
	switch v := r.(type) {
	case rbac.SingleRequirement:
		return "single " + string(v.Op.EntityType)
	case rbac.ScopeRequirement:
		return "scope " + string(v.Op.EntityType)
	case rbac.GlobalRequirement:
		return "global " + string(v.Op.EntityType)
	}
	t.Fatalf("unexpected requirement %T", r)
	return ""
}

func TestScopedAccessOfASessionPreset(t *testing.T) {
	p := presetOf(targetOf(metricpreset.TargetSession))
	cases := []struct {
		kind  metricpreset.ScopeKind
		want  string
		label string
	}{
		{metricpreset.ScopeSession, "single session", metricpreset.LabelSession},
		{metricpreset.ScopeDeployment, "single deployment", metricpreset.LabelDeployment},
		{metricpreset.ScopeUser, "scope session_metric", metricpreset.LabelUser},
		{metricpreset.ScopeProject, "scope session_metric", metricpreset.LabelProject},
		{metricpreset.ScopeDomain, "scope session_metric", metricpreset.LabelDomain},
		// A role of a project applies in the resource group the project is linked to, so the
		// scope READ would show the sessions of the other projects: the global READ is asked.
		{metricpreset.ScopeAgent, "global session_metric", metricpreset.LabelAgent},
		{metricpreset.ScopeResourceGroup, "global session_metric", metricpreset.LabelResourceGroup},
	}
	for _, c := range cases {
		t.Run(string(c.kind), func(t *testing.T) {
			scope := scopeOf(c.kind)
			a, err := p.ScopedAccess(scope)
			if err != nil {
				t.Fatal(err)
			}
			if got := requirementName(t, a.Requirement); got != c.want {
				t.Errorf("requirement = %q, want %q", got, c.want)
			}
			if len(a.Matchers) != 1 || a.Matchers[0] != (metricpreset.Matcher{Name: c.label, Value: scope.ID.String()}) {
				t.Errorf("matchers = %+v, want %s=%s", a.Matchers, c.label, scope.ID)
			}
			if c.want == "scope session_metric" {
				if sr := a.Requirement.(rbac.ScopeRequirement); len(sr.Scopes) != 1 || sr.Scopes[0] != scope.Runtime() {
					t.Errorf("scopes = %v, want %v", sr.Scopes, scope.Runtime())
				}
			}
		})
	}
}

func TestScopedAccessOfAnAgentPreset(t *testing.T) {
	p := presetOf(targetOf(metricpreset.TargetAgent))
	for _, kind := range []metricpreset.ScopeKind{metricpreset.ScopeAgent, metricpreset.ScopeResourceGroup} {
		scope := scopeOf(kind)
		a, err := p.ScopedAccess(scope)
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		if got := requirementName(t, a.Requirement); got != "scope agent_metric" {
			t.Errorf("%s: requirement = %q", kind, got)
		}
		// A container that exports a metric of a node metric's name has a session, a node metric
		// has none.
		want := []metricpreset.Matcher{{Name: scope.Label(), Value: scope.ID.String()}, {Name: metricpreset.LabelSession}}
		if len(a.Matchers) != 2 || a.Matchers[0] != want[0] || a.Matchers[1] != want[1] {
			t.Errorf("%s: matchers = %+v, want %+v", kind, a.Matchers, want)
		}
	}
	for _, kind := range []metricpreset.ScopeKind{
		metricpreset.ScopeSession, metricpreset.ScopeDeployment, metricpreset.ScopeUser, metricpreset.ScopeProject, metricpreset.ScopeDomain,
	} {
		if _, err := p.ScopedAccess(scopeOf(kind)); !hasKind(err, errcode.InvalidInput) {
			t.Errorf("%s: err = %v, want InvalidInput", kind, err)
		}
	}
}

func TestAPresetWithNoTargetRunsOnlyOverTheWholeSystem(t *testing.T) {
	p := presetOf(nil)
	for _, kind := range []metricpreset.ScopeKind{metricpreset.ScopeProject, metricpreset.ScopeAgent, metricpreset.ScopeSession} {
		if _, err := p.ScopedAccess(scopeOf(kind)); !hasKind(err, errcode.InvalidInput) {
			t.Errorf("%s: err = %v, want InvalidInput", kind, err)
		}
	}
	a := p.GlobalAccess()
	if got := requirementName(t, a.Requirement); got != "global metric_preset" {
		t.Errorf("requirement = %q", got)
	}
	if len(a.Matchers) != 1 || a.Matchers[0] != (metricpreset.Matcher{Name: metricpreset.LabelSession}) {
		t.Errorf("matchers = %+v", a.Matchers)
	}
}

func TestGlobalAccess(t *testing.T) {
	session := presetOf(targetOf(metricpreset.TargetSession)).GlobalAccess()
	if got := requirementName(t, session.Requirement); got != "global session_metric" || len(session.Matchers) != 0 {
		t.Errorf("session: %q %+v", got, session.Matchers)
	}
	agent := presetOf(targetOf(metricpreset.TargetAgent)).GlobalAccess()
	if got := requirementName(t, agent.Requirement); got != "global agent_metric" || len(agent.Matchers) != 1 {
		t.Errorf("agent: %q %+v", got, agent.Matchers)
	}
	if got := requirementName(t, metricpreset.PreviewAccess().Requirement); got != "global metric_preset" {
		t.Errorf("preview: %q", got)
	}
}

func hasKind(err error, k errcode.Kind) bool {
	got, ok := errcode.KindOf(err)
	return ok && got == k
}

func plan(t *testing.T, p metricpreset.MetricPreset, a metricpreset.Access, in metricpreset.ExecuteInput) metricpreset.Plan {
	t.Helper()
	pl, err := p.PlanRun(a, in, "5m")
	if err != nil {
		t.Fatal(err)
	}
	return pl
}

func TestPlanFillsTheTemplate(t *testing.T) {
	p := presetOf(targetOf(metricpreset.TargetSession))
	pl := plan(t, p, metricpreset.Access{}, metricpreset.ExecuteInput{
		FilterLabels: []metricpreset.LabelFilter{{Key: "a", Value: "1"}, {Key: "b", Value: `x"y\z` + "\n"}},
		GroupLabels:  []string{"z", "a", "z"},
	})
	want := `sum(rate(m{a="1",b="x\"y\\z\n"}[5m])) by (a,z)`
	if pl.Expr != want {
		t.Errorf("expr = %s, want %s", pl.Expr, want)
	}
}

func TestPlanPicksTheWindowInOrder(t *testing.T) {
	p := presetOf(targetOf(metricpreset.TargetSession))
	cases := []struct {
		name    string
		preset  *string
		request *string
		want    string
	}{
		{"the server default", nil, nil, "[5m]"},
		{"the preset", strPtr("10m"), nil, "[10m]"},
		{"the request over the preset", strPtr("10m"), strPtr("1h"), "[1h]"},
	}
	for _, c := range cases {
		p.TimeWindow = c.preset
		pl := plan(t, p, metricpreset.Access{}, metricpreset.ExecuteInput{TimeWindow: c.request})
		if !strings.Contains(pl.Expr, c.want) {
			t.Errorf("%s: expr = %s, want %s", c.name, pl.Expr, c.want)
		}
	}
}

func strPtr(s string) *string { return &s }

func TestAValueCannotFillAPlaceholderAgain(t *testing.T) {
	p := presetOf(nil)
	pl := plan(t, p, metricpreset.Access{}, metricpreset.ExecuteInput{
		FilterLabels: []metricpreset.LabelFilter{{Key: "a", Value: "${{window}}"}},
	})
	if !strings.Contains(pl.Expr, `a="${{window}}"`) {
		t.Errorf("expr = %s", pl.Expr)
	}
}

func TestPlanRefusesALabelThePresetDoesNotAllow(t *testing.T) {
	p := presetOf(targetOf(metricpreset.TargetSession))
	p.FilterLabels = []string{"backendai_kernel_id"}
	p.GroupLabels = []string{"backendai_user_id"}
	ok := metricpreset.ExecuteInput{
		FilterLabels: []metricpreset.LabelFilter{{Key: "backendai_kernel_id", Value: "k"}},
		GroupLabels:  []string{"backendai_user_id"},
	}
	if _, err := p.PlanRun(metricpreset.Access{}, ok, "5m"); err != nil {
		t.Fatalf("allowed labels: %v", err)
	}
	bad := map[string]metricpreset.ExecuteInput{
		"filter": {FilterLabels: []metricpreset.LabelFilter{{Key: "other", Value: "k"}}},
		"group":  {GroupLabels: []string{"other"}},
	}
	for name, in := range bad {
		_, err := p.PlanRun(metricpreset.Access{}, in, "5m")
		if !hasKind(err, errcode.InvalidInput) || !strings.Contains(err.Error(), `"other"`) {
			t.Errorf("%s: err = %v, want InvalidInput naming the label", name, err)
		}
	}
	p.FilterLabels, p.GroupLabels = []string{}, []string{}
	if _, err := p.PlanRun(metricpreset.Access{}, bad["filter"], "5m"); err != nil {
		t.Errorf("an empty list means no limit: %v", err)
	}
}

func TestPlanRefusesTheLabelOfTheScope(t *testing.T) {
	p := presetOf(targetOf(metricpreset.TargetSession))
	scope := scopeOf(metricpreset.ScopeProject)
	a, err := p.ScopedAccess(scope)
	if err != nil {
		t.Fatal(err)
	}
	in := metricpreset.ExecuteInput{FilterLabels: []metricpreset.LabelFilter{{Key: metricpreset.LabelProject, Value: uuid.Must(uuid.NewV7()).String()}}}
	if _, err := p.PlanRun(a, in, "5m"); !hasKind(err, errcode.InvalidInput) {
		t.Errorf("err = %v, want InvalidInput", err)
	}
}

func TestPlanChecksTheInput(t *testing.T) {
	p := presetOf(nil)
	now := time.Now()
	bad := map[string]metricpreset.ExecuteInput{
		"label name":   {FilterLabels: []metricpreset.LabelFilter{{Key: `a="x"} or {b`, Value: "v"}}},
		"group name":   {GroupLabels: []string{"a b"}},
		"window":       {TimeWindow: strPtr("5 minutes")},
		"step":         {TimeRange: &metricpreset.TimeRange{Start: now, End: now.Add(time.Hour), Step: "often"}},
		"reversed":     {TimeRange: &metricpreset.TimeRange{Start: now, End: now.Add(-time.Hour), Step: "60s"}},
		"empty window": {TimeWindow: strPtr("")},
	}
	for name, in := range bad {
		if _, err := p.PlanRun(metricpreset.Access{}, in, "5m"); !hasKind(err, errcode.InvalidInput) {
			t.Errorf("%s: err = %v, want InvalidInput", name, err)
		}
	}
	ok := metricpreset.ExecuteInput{TimeRange: &metricpreset.TimeRange{Start: now, End: now.Add(time.Hour), Step: "60s"}}
	pl, err := p.PlanRun(metricpreset.Access{}, ok, "5m")
	if err != nil || pl.Range == nil {
		t.Errorf("range = %+v, %v", pl.Range, err)
	}
}

func TestPlanPreviewChecksTheTemplate(t *testing.T) {
	if _, err := metricpreset.PlanPreview(metricpreset.PreviewAccess(), metricpreset.PreviewInput{QueryTemplate: "m{{labels}}"}, "5m"); !hasKind(err, errcode.InvalidInput) {
		t.Errorf("an old template: %v", err)
	}
	pl, err := metricpreset.PlanPreview(metricpreset.PreviewAccess(), metricpreset.PreviewInput{
		QueryTemplate: "up{${{labels}}}",
		Run:           metricpreset.ExecuteInput{FilterLabels: []metricpreset.LabelFilter{{Key: "job", Value: "x"}}},
	}, "5m")
	if err != nil || pl.Expr != `up{job="x"}` {
		t.Errorf("plan = %+v, %v", pl, err)
	}
}

// `${{labels}}` holds the conditions of the access, then the labels of the request, and it is left
// out with its comma when it holds none.
func TestPlanPutsTheConditionsOfTheAccessInTheLabels(t *testing.T) {
	p := presetOf(targetOf(metricpreset.TargetSession))
	p.QueryTemplate = `avg(m{${{labels}},kind="cuda"})`
	scope := scopeOf(metricpreset.ScopeProject)
	a, err := p.ScopedAccess(scope)
	if err != nil {
		t.Fatal(err)
	}
	pl := plan(t, p, a, metricpreset.ExecuteInput{FilterLabels: []metricpreset.LabelFilter{{Key: "x", Value: "1"}}})
	want := `avg(m{backendai_project_id="` + scope.ID.String() + `",x="1",kind="cuda"})`
	if pl.Expr != want {
		t.Errorf("expr = %s, want %s", pl.Expr, want)
	}
	pl = plan(t, p, metricpreset.Access{}, metricpreset.ExecuteInput{})
	if pl.Expr != `avg(m{kind="cuda"})` {
		t.Errorf("expr = %s", pl.Expr)
	}
	p.QueryTemplate = `m{${{ labels }} ,kind="cuda"}`
	if pl = plan(t, p, metricpreset.Access{}, metricpreset.ExecuteInput{}); pl.Expr != `m{kind="cuda"}` {
		t.Errorf("expr = %s", pl.Expr)
	}
}

// A range query is at most 11000 steps: the server refuses a longer one before
// the metric store does.
func TestARangeOverTheLimitOfPointsIsRefused(t *testing.T) {
	p := presetOf(targetOf(metricpreset.TargetSession))
	end := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name  string
		start time.Time
		step  string
		ok    bool
	}{
		{"11000 steps", end.Add(-11000 * time.Second), "1s", true},
		{"11001 steps", end.Add(-11001 * time.Second), "1s", false},
		{"year 1 to 9999", time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC), "10d", false},
		{"a month at 60s", end.Add(-30 * 24 * time.Hour), "60s", false},
		{"a month at 5m", end.Add(-30 * 24 * time.Hour), "5m", true},
		{"a compound step", end.Add(-24 * time.Hour), "1m30s", true},
		{"a step of zero", end.Add(-time.Hour), "0s", false},
		{"a step in milliseconds", end.Add(-2 * time.Minute), "10ms", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			stop := end
			if c.start.Year() == 1 {
				stop = time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC)
			}
			in := metricpreset.ExecuteInput{TimeRange: &metricpreset.TimeRange{Start: c.start, End: stop, Step: c.step}}
			_, err := p.PlanRun(metricpreset.Access{}, in, "5m")
			if c.ok && err != nil {
				t.Fatalf("err = %v", err)
			}
			if !c.ok && !hasKind(err, errcode.InvalidInput) {
				t.Fatalf("err = %v, want InvalidInput", err)
			}
		})
	}
}
