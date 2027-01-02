package deployment_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	deploymententity "github.com/lablup/backend.ai/internal/domain/entity/deployment"
)

// replaceToTheEnd runs the replacement of n replicas of sessions, all serving, where each pass
// ends sessions, then the ended ones leave and the replicas of the environment get ready.
func replaceToTheEnd(t *testing.T, n int32, steps deployment.GroupSteps) []string {
	t.Helper()
	floor := max(0, n-steps.MaxUnavailable)
	serving, terminating, ready := n, int32(0), int32(0)
	var trace []string
	for range 4*n + 4 {
		number := deployment.MigrationNumber(n, steps.MaxSurge, serving+terminating, ready)
		if serving+terminating+number > n+steps.MaxSurge && number > 0 {
			t.Fatalf("%d sessions and %d replicas are past %d+%d", serving+terminating, number, n, steps.MaxSurge)
		}
		ready = number
		stop := deployment.SessionReplacement{Replicas: n, Steps: steps, Ready: ready, Live: serving, Serving: serving}.Stop()
		serving -= stop
		terminating = stop
		trace = append(trace, fmt.Sprintf("env=%d stop=%d", number, stop))
		if serving+ready < floor {
			t.Fatalf("%d serve, less than %d: %v", serving+ready, floor, trace)
		}
		if serving == 0 && terminating == 0 && ready == n {
			return trace
		}
		terminating = 0
	}
	t.Fatalf("the replacement does not end: %v", trace)
	return nil
}

func TestTheReplacementOfSessionsEndsWithinTheSteps(t *testing.T) {
	t.Parallel()
	for n := int32(1); n <= 5; n++ {
		for surge := int32(0); surge <= n; surge++ {
			for unavailable := int32(0); unavailable <= n; unavailable++ {
				if surge == 0 && unavailable == 0 {
					continue
				}
				replaceToTheEnd(t, n, deployment.GroupSteps{MaxSurge: surge, MaxUnavailable: unavailable})
			}
		}
	}
}

func TestSessionReplacementStop(t *testing.T) {
	t.Parallel()
	one := deployment.GroupSteps{MaxSurge: 1}
	down := deployment.GroupSteps{MaxUnavailable: 1}
	cases := map[string]struct {
		in   deployment.SessionReplacement
		want int32
	}{
		"nothing ready with a surge":      {in: deployment.SessionReplacement{Replicas: 3, Steps: one, Live: 3, Serving: 3}},
		"one ready":                       {in: deployment.SessionReplacement{Replicas: 3, Steps: one, Ready: 1, Live: 3, Serving: 3}, want: 1},
		"no surge ends the unavailable":   {in: deployment.SessionReplacement{Replicas: 3, Steps: down, Live: 3, Serving: 3}, want: 1},
		"no surge waits for the replica":  {in: deployment.SessionReplacement{Replicas: 3, Steps: down, Live: 2, Serving: 2}},
		"those not serving cost nothing":  {in: deployment.SessionReplacement{Replicas: 3, Steps: one, Ready: 1, Live: 3, Serving: 1}, want: 1},
		"none serving is ended at a loss": {in: deployment.SessionReplacement{Replicas: 3, Steps: one, Live: 3, Serving: 0}},
		"a number of 0":                   {in: deployment.SessionReplacement{Steps: one, Live: 3, Serving: 3}, want: 3},
	}
	for name, tc := range cases {
		if got := tc.in.Stop(); got != tc.want {
			t.Errorf("%s: stop = %d, want %d", name, got, tc.want)
		}
	}

	rolling := deployment.GroupCounts{Primary: true, Strategy: deployment.StrategyRolling, Replicas: 5}
	raised := deployment.DueSessionReplacement{Counts: rolling, Record: deployment.EnvironmentGroupRecord{Applied: &deployment.AppliedGroup{Replicas: 1, Asked: &deployment.GroupAsk{Replicas: 3, MaxSurge: 1}}}, Ready: 1, Live: 3, Serving: 3}
	if got := raised.Stop(); got != 1 {
		t.Errorf("stop with a number not applied yet = %d, want 1", got)
	}
	raised.Record.Applied.Asked.Replicas = 0
	if got := raised.Stop(); got != 0 {
		t.Errorf("stop after an applied number of 0 = %d, want 0", got)
	}
}

func TestMigrationNumber(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ n, surge, sessions, want int32 }{
		{n: 3, surge: 1, sessions: 3, want: 1},
		{n: 3, surge: 0, sessions: 3, want: 0},
		{n: 3, surge: 1, sessions: 0, want: 3},
		{n: 2, surge: 0, sessions: 5, want: 0},
		{n: 0, surge: 1, sessions: 3, want: 0},
	} {
		if got := deployment.MigrationNumber(tc.n, tc.surge, tc.sessions, 0); got != tc.want {
			t.Errorf("number of %d with surge %d and %d sessions = %d, want %d", tc.n, tc.surge, tc.sessions, got, tc.want)
		}
	}
}

// A blue-green target group that is filled ends the sessions past its own number, not all of them.
func TestTheSessionsOfAFillingGroupStay(t *testing.T) {
	t.Parallel()
	for filling, want := range map[bool]int32{true: 1, false: 3} {
		due := deployment.DueSessionReplacement{
			Counts: deployment.GroupCounts{Strategy: deployment.StrategyBlueGreen, Replicas: 3, Filling: filling},
			Record: deployment.EnvironmentGroupRecord{Applied: &deployment.AppliedGroup{
				Replicas: 1, MaxUnavailable: 1, Asked: &deployment.GroupAsk{Replicas: 3, MaxSurge: 1},
			}},
			Ready: 1, Live: 3, Serving: 3,
		}
		if got := due.Stop(); got != want {
			t.Errorf("filling %v: stop = %d, want %d", filling, got, want)
		}
	}
}

// A number or a strategy that is not applied yet ends no more than it allows.
func TestTheSessionsEndWithinTheNumberAndTheStrategyNow(t *testing.T) {
	t.Parallel()
	applied := deployment.EnvironmentGroupRecord{Applied: &deployment.AppliedGroup{
		Replicas: 0, MaxUnavailable: 5, Asked: &deployment.GroupAsk{Replicas: 10, MaxUnavailable: 5},
	}}
	for name, tc := range map[string]struct {
		replicas int32
		settings string
		want     int32
	}{
		"as applied":          {replicas: 10, settings: `{"max_surge": {"count": 0}, "max_unavailable": {"percent": 0.5}}`, want: 5},
		"a lower number":      {replicas: 2, settings: `{"max_surge": {"count": 0}, "max_unavailable": {"percent": 0.5}}`, want: 9},
		"a stricter strategy": {replicas: 10, settings: `{"max_surge": {"count": 0}, "max_unavailable": {"percent": 0.1}}`, want: 1},
	} {
		due := deployment.DueSessionReplacement{
			Counts:   deployment.GroupCounts{Primary: true, Strategy: deployment.StrategyRolling, Replicas: tc.replicas},
			Settings: []byte(tc.settings), Record: applied, Live: 10, Serving: 10,
		}
		if got := due.Stop(); got != tc.want {
			t.Errorf("%s: stop = %d, want %d", name, got, tc.want)
		}
	}
}

// No ready replica reported before a change of revision was seen ends a session.
func TestATurningGroupCountsNoReplica(t *testing.T) {
	t.Parallel()
	current := newRevision()
	for turning, want := range map[bool]int32{true: 0, false: 2} {
		due := deployment.DueSessionReplacement{
			Counts:   deployment.GroupCounts{Primary: true, Strategy: deployment.StrategyRolling, Replicas: 3},
			Settings: []byte(`{"max_surge": {"count": 0}, "max_unavailable": {"count": 1}}`),
			Record: deployment.EnvironmentGroupRecord{Applied: &deployment.AppliedGroup{
				Target: current, Replicas: 2, MaxUnavailable: 1, Asked: &deployment.GroupAsk{Replicas: 3, MaxUnavailable: 1},
			}},
			Turning: turning, Current: current, Ready: 2, ReadyApplied: 2, Live: 2, Serving: 2,
		}
		if got := due.Stop(); got != want {
			t.Errorf("turning %v: stop = %d, want %d", turning, got, want)
		}
	}
}

// A way back sent and not answered may be taken: the ready replicas of the applied revision may
// be removed for it, so that none of them ends a session.
func TestAWayBackNotAnsweredCountsNoReplica(t *testing.T) {
	t.Parallel()
	current, next := newRevision(), newRevision()
	due := deployment.DueSessionReplacement{
		Counts:   deployment.GroupCounts{Primary: true, Strategy: deployment.StrategyRolling, Replicas: 2},
		Settings: []byte(`{"max_surge": {"count": 0}, "max_unavailable": {"count": 1}}`),
		Record: deployment.EnvironmentGroupRecord{Applied: &deployment.AppliedGroup{
			Target: next, Replicas: 1, MaxUnavailable: 1, Asked: &deployment.GroupAsk{Replicas: 2, MaxUnavailable: 1},
		}, Sending: &current},
		Current: current, Ready: 1, ReadyApplied: 1, Live: 1, Serving: 1,
	}
	if got := due.Stop(); got != 0 {
		t.Errorf("stop = %d, want 0", got)
	}
}

// A way back to the revision of the sessions is not answered, then the applied revision is sent
// again and accepted: the environment may have changed the revision twice.
func TestAnAcceptanceAfterCallsOfTwoRevisionsTurnsTheGroup(t *testing.T) {
	t.Parallel()
	current, next := newRevision(), newRevision()
	now := time.Now()
	applied := deployment.AppliedGroup{
		Target: next, Replicas: 2, MaxUnavailable: 1, Asked: &deployment.GroupAsk{Replicas: 3, MaxUnavailable: 1},
	}
	mark := deployment.EnvironmentGroupRecord{Applied: &applied}
	stop := func() int32 {
		return deployment.DueSessionReplacement{
			Counts:   deployment.GroupCounts{Primary: true, Strategy: deployment.StrategyRolling, Replicas: 3},
			Settings: []byte(`{"max_surge": {"count": 0}, "max_unavailable": {"count": 1}}`),
			Record:   mark, Turning: mark.Turning(time.Second),
			Current: current, Ready: 2, ReadyApplied: 2, Live: 1, Serving: 1,
		}.Stop()
	}
	for _, target := range []deploymententity.RevisionID{current, next} {
		mark, _ = mark.Begin(deployment.BegunApply{Apply: deployment.AppliedGroup{Target: target, Replicas: 2, At: now}, Current: &current})
	}
	if got := stop(); !mark.Mixed || got != 0 {
		t.Errorf("mixed = %v, stop = %d before the answer", mark.Mixed, got)
	}
	mark = mark.Accept(applied, now)
	if got := stop(); mark.Mixed || mark.TurnedAt == nil || got != 0 {
		t.Errorf("accepted: mixed = %v, turned at %v, stop = %d", mark.Mixed, mark.TurnedAt, got)
	}
}

// With no surge and no ready replica of the new revision the environment may wait for the places
// of the sessions, so the unavailable number of them ends.
func TestSessionsEndWithNoSurgeWhileTheNewRevisionIsNotReady(t *testing.T) {
	t.Parallel()
	current := newRevision()
	due := deployment.DueSessionReplacement{
		Counts:   deployment.GroupCounts{Primary: true, Strategy: deployment.StrategyRolling, Replicas: 3},
		Settings: []byte(`{"max_surge": {"count": 0}, "max_unavailable": {"count": 1}}`),
		Record: deployment.EnvironmentGroupRecord{Applied: &deployment.AppliedGroup{
			Target: newRevision(), Replicas: 1, MaxUnavailable: 1, Asked: &deployment.GroupAsk{Replicas: 3, MaxUnavailable: 1},
		}},
		Current: current, Live: 3, Serving: 3,
	}
	if got := due.Stop(); got != 1 {
		t.Errorf("stop = %d, want 1", got)
	}
}
