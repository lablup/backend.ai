package deployment_test

import (
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/domain/deployment"
)

func TestNextRollingCountsReachesTheTargetRevision(t *testing.T) {
	settings, err := deployment.ParseRolling(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []int32{1, 3, 4, 10} {
		in := deployment.RollingStepInput{
			Replicas: n, Surge: settings.MaxSurge.Surge(n), Unavailable: settings.MaxUnavailable.Unavailable(n),
			HasCurrent: true, LiveCurrent: n,
		}
		steps := 0
		for ; steps < 20; steps++ {
			next := deployment.NextRollingCounts(in)
			if next.Current == 0 && next.Target == n {
				break
			}
			if next.Current+next.Target > n+in.Surge {
				t.Fatalf("n=%d step %d: %+v is over the surge", n, steps, next)
			}
			if next.Current+next.Target < n-in.Unavailable {
				t.Fatalf("n=%d step %d: %+v is under the unavailable limit", n, steps, next)
			}
			in.LiveCurrent, in.Target = next.Current, next.Target
		}
		if steps == 20 {
			t.Fatalf("n=%d: the rolling steps did not finish", n)
		}
	}
}

func TestNextRollingCountsOfTheFirstDeploymentFillsAtOnce(t *testing.T) {
	got := deployment.NextRollingCounts(deployment.RollingStepInput{Replicas: 3, Surge: 2})
	if want := (deployment.Counts{Current: 0, Target: 3}); got != want {
		t.Fatalf("counts = %+v, want %+v", got, want)
	}
}

func TestNextRollingCountsOfThePercentSteps(t *testing.T) {
	first := deployment.NextRollingCounts(deployment.RollingStepInput{Replicas: 4, Surge: 2, HasCurrent: true, LiveCurrent: 4})
	if want := (deployment.Counts{Current: 4, Target: 2}); first != want {
		t.Fatalf("first = %+v, want %+v", first, want)
	}
	second := deployment.NextRollingCounts(deployment.RollingStepInput{Replicas: 4, Surge: 2, HasCurrent: true, LiveCurrent: 4, Target: 2})
	if want := (deployment.Counts{Current: 2, Target: 4}); second != want {
		t.Fatalf("second = %+v, want %+v", second, want)
	}
}

func TestPlanScale(t *testing.T) {
	cases := map[string]struct {
		in   deployment.ScaleInput
		want deployment.ScalePlan
	}{
		"nothing to do":                 {in: deployment.ScaleInput{Want: deployment.Counts{Current: 3}, Live: deployment.Counts{Current: 3}, FillCurrent: true}},
		"fills the current side":        {in: deployment.ScaleInput{Want: deployment.Counts{Current: 3}, Live: deployment.Counts{Current: 1}, FillCurrent: true}, want: deployment.ScalePlan{CreateCurrent: 2}},
		"does not fill while deploying": {in: deployment.ScaleInput{Want: deployment.Counts{Current: 3, Target: 1}, Live: deployment.Counts{Current: 1}, HasTarget: true}, want: deployment.ScalePlan{CreateTarget: 1}},
		"stops the extra current":       {in: deployment.ScaleInput{Want: deployment.Counts{Current: 1}, Live: deployment.Counts{Current: 3}}, want: deployment.ScalePlan{StopCurrent: 2}},
		"creates and stops by revision": {in: deployment.ScaleInput{Want: deployment.Counts{Current: 1, Target: 3}, Live: deployment.Counts{Current: 2, Target: 1}, HasTarget: true}, want: deployment.ScalePlan{StopCurrent: 1, CreateTarget: 2}},
		"no target revision to fill":    {in: deployment.ScaleInput{Want: deployment.Counts{Target: 2}}},
		"stops the target side over":    {in: deployment.ScaleInput{Want: deployment.Counts{Target: 1}, Live: deployment.Counts{Target: 2}}, want: deployment.ScalePlan{StopTarget: 1}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if got := deployment.PlanScale(c.in); got != c.want {
				t.Fatalf("plan = %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestPlanTraffic(t *testing.T) {
	cases := map[string]struct {
		in   deployment.TrafficInput
		want deployment.TrafficPlan
	}{
		"manual blue_green waits": {
			in:   deployment.TrafficInput{Strategy: deployment.StrategyBlueGreen, Settings: []byte(`{}`), ReadyFor: time.Hour},
			want: deployment.TrafficPlan{},
		},
		"auto blue_green waits for the delay": {
			in:   deployment.TrafficInput{Strategy: deployment.StrategyBlueGreen, Settings: []byte(`{"auto_promote":true,"promote_delay_seconds":60}`), ReadyFor: 30 * time.Second},
			want: deployment.TrafficPlan{},
		},
		"auto blue_green promotes after the delay": {
			in:   deployment.TrafficInput{Strategy: deployment.StrategyBlueGreen, Settings: []byte(`{"auto_promote":true,"promote_delay_seconds":60}`), ReadyFor: time.Minute},
			want: deployment.TrafficPlan{Weight: 100, Changed: true, Switch: true},
		},
		"blue_green at the full weight switches": {
			in:   deployment.TrafficInput{Strategy: deployment.StrategyBlueGreen, Settings: []byte(`{}`), Weight: 100},
			want: deployment.TrafficPlan{Weight: 100, Switch: true},
		},
		"canary waits for the interval": {
			in:   deployment.TrafficInput{Strategy: deployment.StrategyCanary, Settings: []byte(`{"step_weight":25,"step_interval_seconds":60}`), Weight: 25, SinceChange: 59 * time.Second},
			want: deployment.TrafficPlan{Weight: 25},
		},
		"canary adds a step": {
			in:   deployment.TrafficInput{Strategy: deployment.StrategyCanary, Settings: []byte(`{"step_weight":25,"step_interval_seconds":60}`), Weight: 25, SinceChange: time.Minute},
			want: deployment.TrafficPlan{Weight: 50, Changed: true},
		},
		"canary stops at the full weight and switches": {
			in:   deployment.TrafficInput{Strategy: deployment.StrategyCanary, Settings: []byte(`{"step_weight":30}`), Weight: 80},
			want: deployment.TrafficPlan{Weight: 100, Changed: true, Switch: true},
		},
		"canary default step is 20": {
			in:   deployment.TrafficInput{Strategy: deployment.StrategyCanary},
			want: deployment.TrafficPlan{Weight: 20, Changed: true},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := deployment.PlanTraffic(c.in)
			if err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Fatalf("plan = %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestPlanTrafficRejectsAnUnknownStrategy(t *testing.T) {
	if _, err := deployment.PlanTraffic(deployment.TrafficInput{Strategy: "shadow"}); err == nil {
		t.Fatal("an unknown strategy was planned")
	}
}

func TestScaleRuleDecide(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	n := func(v int32) *int32 { return &v }
	rule := deployment.ScaleRule{MinThreshold: f(20), MaxThreshold: f(80), StepSize: 2, MinReplicas: n(1), MaxReplicas: n(5)}
	cases := map[string]struct {
		current int32
		value   float64
		want    int32
		changed bool
	}{
		"inside the thresholds": {current: 3, value: 50, want: 3},
		"over the max":          {current: 3, value: 90, want: 5, changed: true},
		"stops at the max":      {current: 4, value: 90, want: 5, changed: true},
		"already at the max":    {current: 5, value: 90, want: 5},
		"under the min":         {current: 4, value: 10, want: 2, changed: true},
		"stops at the min":      {current: 2, value: 10, want: 1, changed: true},
		"already at the min":    {current: 1, value: 10, want: 1},
		"above the replica max": {current: 7, value: 90, want: 7},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			got, changed := rule.Decide(c.current, c.value)
			if got != c.want || changed != c.changed {
				t.Fatalf("Decide(%d, %v) = %d, %v; want %d, %v", c.current, c.value, got, changed, c.want, c.changed)
			}
		})
	}
}

func TestTargetCount(t *testing.T) {
	desired := int32(5)
	if got := deployment.TargetCount(3, &desired); got != 5 {
		t.Fatalf("count with a desired count = %d, want 5", got)
	}
	if got := deployment.TargetCount(3, nil); got != 3 {
		t.Fatalf("count without it = %d, want 3", got)
	}
}

// A replacement stops no serving replica past Want-Unavailable and keeps at most Want+Surge live.
func TestPlanReplace(t *testing.T) {
	for name, c := range map[string]struct {
		in   deployment.ReplaceInput
		want deployment.ScalePlan
	}{
		"unavailable stops one and creates one": {
			deployment.ReplaceInput{Want: 3, Unavailable: 1, Live: 3, Serving: 3, Undeclared: 3, UndeclaredServing: 3},
			deployment.ScalePlan{CreateCurrent: 1, StopUndeclared: 1},
		},
		"waits for the new one to serve": {
			deployment.ReplaceInput{Want: 3, Unavailable: 1, Live: 3, Serving: 2, Undeclared: 2, UndeclaredServing: 2},
			deployment.ScalePlan{},
		},
		"surge creates before it stops": {
			deployment.ReplaceInput{Want: 2, Surge: 1, Live: 2, Serving: 2, Undeclared: 2, UndeclaredServing: 2},
			deployment.ScalePlan{CreateCurrent: 1},
		},
		"stops an old one once the new one serves": {
			deployment.ReplaceInput{Want: 2, Surge: 1, Live: 3, Serving: 3, Undeclared: 2, UndeclaredServing: 2},
			deployment.ScalePlan{CreateCurrent: 1, StopUndeclared: 1},
		},
		"stops the old ones that do not serve": {
			deployment.ReplaceInput{Want: 2, Live: 2, Undeclared: 2},
			deployment.ScalePlan{CreateCurrent: 2, StopUndeclared: 2},
		},
		"a lowered count stops the surplus of both": {
			deployment.ReplaceInput{Want: 1, Surge: 1, Live: 3, Serving: 3, Undeclared: 1, UndeclaredServing: 1},
			deployment.ScalePlan{StopCurrent: 1, StopUndeclared: 1},
		},
		"a count of 0 stops all": {
			deployment.ReplaceInput{Live: 2, Serving: 2, Undeclared: 2, UndeclaredServing: 2},
			deployment.ScalePlan{StopUndeclared: 2},
		},
		"both counts 0 take an unavailable of 1": {
			deployment.ReplaceInput{Want: 1, Live: 1, Serving: 1, Undeclared: 1, UndeclaredServing: 1},
			deployment.ScalePlan{CreateCurrent: 1, StopUndeclared: 1},
		},
	} {
		t.Run(name, func(t *testing.T) {
			if got := deployment.PlanReplace(c.in); got != c.want {
				t.Errorf("plan = %+v, want %+v", got, c.want)
			}
		})
	}
}
