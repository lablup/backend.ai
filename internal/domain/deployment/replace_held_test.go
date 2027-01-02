package deployment_test

import (
	"slices"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	deploymententity "github.com/lablup/backend.ai/internal/domain/entity/deployment"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
)

// oneSurge is a rolling strategy with a surge of 1 and no unavailable replica.
const oneSurge = `{"max_surge":{"count":1},"max_unavailable":{"count":0}}`

func TestMigrationSteps(t *testing.T) {
	t.Parallel()
	steps := deployment.GroupSteps{MaxSurge: 1, MaxUnavailable: 1}
	for name, tc := range map[string]struct {
		approved, surge, sessions, running int32
		number                             int32
		migrating                          bool
	}{
		"no session":                          {approved: 3, number: 3},
		"all are sessions":                    {approved: 3, sessions: 3, number: 1, migrating: true},
		"one session left":                    {approved: 3, sessions: 1, number: 3, migrating: true},
		"never below what may run":            {approved: 3, sessions: 3, running: 2, number: 2, migrating: true},
		"the approved surge of a replacement": {approved: 4, surge: 1, sessions: 3, number: 1, migrating: true},
	} {
		in := deployment.AppliedGroup{Replicas: 3, Approved: tc.approved, MaxSurge: tc.surge, MaxUnavailable: 1}
		got := deployment.MigrationSteps(in, deployment.SessionMigration{Sessions: tc.sessions, Running: tc.running, Steps: steps})
		if got.Replicas != tc.number || got.Approved != tc.approved || got.MaxSurge != tc.surge || (got.Asked != nil) != tc.migrating {
			t.Errorf("%s: apply = %+v, want %d replicas, approved %d", name, got, tc.number, tc.approved)
		}
		back := got.Unreduced()
		if back.Replicas != in.Replicas || back.Asked != nil || (tc.migrating && back.MaxSurge != steps.MaxSurge) {
			t.Errorf("%s: unreduced = %+v, want %d replicas with the asked steps", name, back, in.Replicas)
		}
	}
}

func TestPostpone(t *testing.T) {
	t.Parallel()
	old, next := newRevision(), newRevision()
	for name, tc := range map[string]struct {
		surge, sessions, ready int32
		applied, current       deploymententity.RevisionID
		postponed              bool
	}{
		"no surge":                 {sessions: 2, ready: 1, applied: old, current: old, postponed: true},
		"not applied yet":          {sessions: 2, ready: 1, current: old, postponed: true},
		"a surge":                  {surge: 1, sessions: 2, ready: 1, applied: old, current: old},
		"no session":               {ready: 1, applied: old, current: old},
		"nothing ready":            {sessions: 2, applied: old, current: old},
		"the revision applied now": {sessions: 2, ready: 1, applied: next, current: old},
		"no revision before":       {sessions: 2, ready: 1},
	} {
		in := deployment.Postponement{Surge: tc.surge, Sessions: tc.sessions, Ready: tc.ready}
		if tc.applied != (deploymententity.RevisionID{}) {
			in.Applied = &deployment.AppliedGroup{Target: tc.applied}
		}
		if tc.current != (deploymententity.RevisionID{}) {
			in.Current = &tc.current
		}
		got, postponed := in.Postpone(deployment.AppliedGroup{Target: next, Replicas: 3, Approved: 4, MaxSurge: 1})
		want := next
		if tc.postponed {
			want = old
		}
		if postponed != tc.postponed || got.Target != want || (postponed && (got.Approved != 3 || got.MaxSurge != 0 || got.MaxUnavailable != 1)) {
			t.Errorf("%s: apply = %+v, postponed = %v", name, got, postponed)
		}
	}
}

// migrating is a group of 3 replicas, one of them of the environment and 2 of sessions, applied
// with revision.
func migrating(revision deploymententity.RevisionID, asked int32) deployment.HeldGroup {
	applied := deployment.AppliedGroup{
		Target: revision, Replicas: 1, MaxUnavailable: 1, Approved: 3,
		Asked: &deployment.GroupAsk{Replicas: 3, MaxSurge: 1},
	}
	return deployment.HeldGroup{
		Wanted:  deployment.AppliedGroup{Target: revision, Replicas: asked, Approved: asked, MaxUnavailable: 1},
		Applied: &applied, ApprovedRevision: &revision, Approved: 3, Current: &revision,
		Strategy: deployment.StrategyRolling, Settings: []byte(oneSurge), Sessions: 2, Running: 1,
	}
}

// A refused increase, a content that cannot be made and a backed off judgement keep what the
// sessions leave out of the approved number, and move on as the sessions end.
func TestAHeldApplyOfAGroupWithSessions(t *testing.T) {
	t.Parallel()
	revision := newRevision()
	type plan func(deployment.HeldGroup) (deployment.HeldApply, bool, error)
	number := func(waiting bool) plan {
		return func(in deployment.HeldGroup) (deployment.HeldApply, bool, error) {
			got, err := in.PlanMoved(deployment.PlanNumber(in, waiting))
			return deployment.HeldApply{Apply: got.Apply}, got.Call, err
		}
	}
	for name, tc := range map[string]struct {
		plan            plan
		asked, sessions int32
		// want is the number asked of the plan, sent what the environment gets of it; no plan
		// with want 0.
		want, sent int32
	}{
		"refused increase":               {plan: deployment.PlanHeld, asked: 5, sessions: 2, want: 3, sent: 2},
		"refused content, nothing moved": {plan: number(false), asked: 3, sessions: 3},
		"refused content, one ended":     {plan: number(false), asked: 3, sessions: 2, want: 3, sent: 2},
		"refused content, an increase":   {plan: number(false), asked: 5, sessions: 2, want: 3, sent: 2},
		"refused content, a decrease":    {plan: number(false), asked: 2, sessions: 2, want: 2, sent: 1},
		"waiting content, an increase":   {plan: number(true), asked: 5, sessions: 2, want: 5, sent: 4},
		"backed off, all ended":          {plan: number(false), asked: 3, want: 3, sent: 3},
		"backed off, nothing moved":      {plan: number(false), asked: 3, sessions: 3},
		"backed off, a decrease":         {plan: number(false), asked: 1, sessions: 2, want: 1, sent: 1},
	} {
		in := migrating(revision, tc.asked)
		in.Sessions = tc.sessions
		got, ok, err := tc.plan(in)
		if err != nil {
			t.Fatal(err)
		}
		if ok != (tc.want > 0) {
			t.Errorf("%s: planned = %v, want %v", name, ok, tc.want > 0)
			continue
		}
		if !ok {
			continue
		}
		steps, err := deployment.StepsOf(in.Strategy, in.Settings, got.Apply.Replicas)
		if err != nil {
			t.Fatal(err)
		}
		sent := deployment.MigrationSteps(got.Apply, deployment.SessionMigration{Sessions: tc.sessions, Running: in.Running, Steps: steps})
		if got.Apply.Replicas != tc.want || sent.Replicas != tc.sent || sent.Approved < 3 && tc.asked >= 3 {
			t.Errorf("%s: plan = %+v, sent %d, want %d sent %d with the approval kept", name, got.Apply, sent.Replicas, tc.want, tc.sent)
		}
	}
}

// A request that goes back to the current revision, refused for its number, keeps the number held
// and drops the places of the sessions only from what is sent.
func TestARevertOfAGroupWithSessions(t *testing.T) {
	t.Parallel()
	current, next := newRevision(), newRevision()
	in := migrating(current, 5)
	in.Applied.Target, in.ApprovedRevision = next, &next
	held, ok, err := deployment.PlanHeld(in)
	if err != nil || !ok {
		t.Fatalf("held = %v %v", ok, err)
	}
	back, ok, err := deployment.PlanRevert(in, held)
	if err != nil || !ok || back.Apply.Target != current || back.Apply.Replicas != 3 || back.Apply.Asked != nil {
		t.Errorf("revert = %+v %v, want 3 replicas of the current revision", back.Apply, ok)
	}
}

func TestTheMarkAsACallBeginsAndIsAccepted(t *testing.T) {
	t.Parallel()
	current, target := newRevision(), newRevision()
	at := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	begin := func(r deployment.EnvironmentGroupRecord, replicas int32, revision deploymententity.RevisionID, at time.Time) (deployment.EnvironmentGroupRecord, bool) {
		return r.Begin(deployment.BegunApply{
			Apply:   deployment.AppliedGroup{Target: revision, Replicas: replicas, At: at},
			Current: &current, HasSessions: true, WithdrawWait: time.Minute,
		})
	}
	first, withdrawable := begin(deployment.EnvironmentGroupRecord{}, 2, target, at)
	if !withdrawable || first.Held() != 2 || *first.Sending != target {
		t.Errorf("first = %+v, withdrawable %v", first, withdrawable)
	}
	if !first.Unaccepted(at) || first.Unaccepted(at.Add(time.Second)) || *first.ApplyingTarget != target {
		t.Errorf("first = %+v, want unaccepted for its own call", first)
	}
	// A call whose answer is unknown may still be taken until the wait passed.
	second, withdrawable := begin(first, 1, current, at.Add(time.Second))
	if withdrawable || second.Held() != 2 || *second.Sending != target || second.ShrunkAt == nil {
		t.Errorf("second = %+v, withdrawable %v", second, withdrawable)
	}
	if _, withdrawable := begin(second, 1, current, at.Add(2*time.Minute)); !withdrawable {
		t.Error("a rejection past the wait withdraws the group")
	}
	applied := second.Accept(deployment.AppliedGroup{Target: current, Replicas: 1}, at.Add(time.Minute))
	if applied.Held() != 1 || applied.Sending != nil || applied.Highest != nil || !applied.ShrunkAt.Equal(at.Add(time.Minute)) {
		t.Errorf("accepted = %+v", applied)
	}
	if _, withdrawable := begin(applied, 1, current, at.Add(time.Hour)); withdrawable {
		t.Error("an accepted group is not withdrawn")
	}
}

func TestReportedReady(t *testing.T) {
	t.Parallel()
	got := deployment.ReportedReady(replicagroup.ReplicaGroupReport{Group: entity.NewID[replicagroup.ReplicaGroupKind](newRevision().UUID()), Replicas: []replicagroup.ReplicaReport{
		{ID: "b", State: replicagroup.ReplicaReady},
		{ID: "c", State: replicagroup.ReplicaRunning},
		{ID: "a", State: replicagroup.ReplicaUnknown},
	}})
	if !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("ready = %v, want a and b", got)
	}
}
