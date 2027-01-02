package deployment_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	deploymententity "github.com/lablup/backend.ai/internal/domain/entity/deployment"
)

func newRevision() deploymententity.RevisionID {
	return entity.NewFieldID[deploymententity.RevisionKind](uuid.Must(uuid.NewV7()))
}

func rolling(wanted deployment.AppliedGroup, current deploymententity.RevisionID) deployment.HeldGroup {
	return deployment.HeldGroup{Wanted: wanted, Current: &current, Strategy: deployment.StrategyRolling, Settings: []byte(`{}`)}
}

func TestARefusedIncreaseRunsOnTheApprovedNumber(t *testing.T) {
	t.Parallel()
	revision, other := newRevision(), newRevision()
	// A group approved for stored replicas whose apply of asked replicas was refused.
	type group struct {
		stored, asked, surge int32
		current              deploymententity.RevisionID
		applied              bool
	}
	cases := map[string]struct {
		in           group
		number, held int32
	}{
		"same revision":       {in: group{stored: 3, asked: 5, surge: 2, current: revision, applied: true}, number: 3, held: 3},
		"replacing":           {in: group{stored: 4, asked: 6, surge: 2, current: other, applied: true}, number: 3, held: 4},
		"approved decrease":   {in: group{stored: 2, asked: 6, surge: 2, current: revision, applied: true}, number: 2, held: 2},
		"a decrease":          {in: group{stored: 4, asked: 1, surge: 1, current: other, applied: true}, number: 1, held: 2},
		"surge is cut":        {in: group{stored: 1, asked: 3, surge: 1, current: other, applied: true}, number: 1, held: 1},
		"not applied yet":     {in: group{stored: 3, asked: 5, current: revision}},
		"nothing is approved": {in: group{stored: 0, asked: 5, current: revision, applied: true}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			in := rolling(deployment.AppliedGroup{Target: revision, Replicas: tc.in.asked, MaxSurge: tc.in.surge}, tc.in.current)
			in.Approved = tc.in.stored
			if tc.in.applied {
				// The group runs 3 replicas, with a surge of 1 while a revision replaces another.
				running := deployment.AppliedGroup{Target: revision, Replicas: 3, Approved: 3, MaxSurge: 1}
				if tc.in.current != revision {
					running.Approved = 4
				}
				if tc.in.stored == 1 {
					running = deployment.AppliedGroup{Target: revision, Replicas: 1, Approved: 1}
				}
				in.Applied, in.ApprovedRevision = &running, &revision
			}
			got, ok, err := deployment.PlanHeld(in)
			if err != nil {
				t.Fatal(err)
			}
			if ok != (tc.held > 0) {
				t.Fatalf("applied = %v, want %v", ok, tc.held > 0)
			}
			if !ok {
				return
			}
			a := got.Apply
			// While a revision replaces another one the surge stays within the approved number.
			over := tc.in.current != revision && a.Replicas+a.MaxSurge > tc.held
			if !got.Held || over || a.Replicas != tc.number || a.Approved != tc.held {
				t.Errorf("apply = %+v, held = %v, want %d replicas, approved %d", a, got.Held, tc.number, tc.held)
			}
		})
	}
}

// A refused increase never lowers the number the environment already runs.
func TestARefusedIncreaseNeverLowersTheAppliedNumber(t *testing.T) {
	t.Parallel()
	revision, old := newRevision(), newRevision()
	settings := map[string][]byte{
		"default": []byte(`{}`),
		"count":   []byte(`{"max_surge": {"count": 3}}`),
		"percent": []byte(`{"max_surge": {"percent": 0.5}}`),
		"all":     []byte(`{"max_surge": {"percent": 1}}`),
		"none":    []byte(`{"max_surge": {"count": 0}, "max_unavailable": {"count": 1}}`),
	}
	for name, setting := range settings {
		for _, replacing := range []bool{false, true} {
			for n := int32(1); n <= 10; n++ {
				current := revision
				if replacing {
					current = old
				}
				running, err := deployment.StepsOf(deployment.StrategyRolling, setting, n)
				if err != nil {
					t.Fatal(err)
				}
				// A surge is approved, and so applied, only while a revision replaces another one.
				stored, surge := n, int32(0)
				if replacing {
					stored, surge = n+running.MaxSurge, running.MaxSurge
				}
				for _, asked := range []int32{n + 1, n + 2, 4 * n, 40} {
					steps, err := deployment.StepsOf(deployment.StrategyRolling, setting, asked)
					if err != nil {
						t.Fatal(err)
					}
					in := rolling(deployment.AppliedGroup{Target: revision, Replicas: asked, MaxSurge: steps.MaxSurge, MaxUnavailable: steps.MaxUnavailable}, current)
					in.Settings, in.Approved, in.ApprovedRevision = setting, stored, &revision
					in.Applied = &deployment.AppliedGroup{
						Target: revision, Replicas: n, Approved: stored, MaxSurge: surge, MaxUnavailable: running.MaxUnavailable,
					}
					got, ok, err := deployment.PlanHeld(in)
					if err != nil || !ok {
						t.Fatalf("held = %v, %v", ok, err)
					}
					a := got.Apply
					if a.Replicas != n || a.MaxSurge != surge || a.Approved != stored {
						t.Errorf("%s surge, replacing %v, %d running, %d asked: apply = %d+%d approved %d, want %d+%d approved %d",
							name, replacing, n, asked, a.Replicas, a.MaxSurge, a.Approved, n, surge, stored)
					}
				}
			}
		}
	}
}

func TestARefusedRevisionRunsOnTheAppliedOne(t *testing.T) {
	t.Parallel()
	applied, asked := newRevision(), newRevision()
	cases := map[string]struct {
		approved deploymententity.RevisionID
		number   int32
		rejudge  bool
	}{
		"the applied revision is the approved one": {approved: applied, number: 2},
		"another revision was approved":            {approved: asked, number: 10, rejudge: true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			in := rolling(deployment.AppliedGroup{Target: asked, Replicas: 12, Approved: 12}, applied)
			in.Approved, in.ApprovedRevision = 2, &tc.approved
			in.Applied = &deployment.AppliedGroup{Target: applied, Replicas: 10, Approved: 10}
			got, ok, err := deployment.PlanHeld(in)
			if err != nil || !ok {
				t.Fatalf("held = %v, %v", ok, err)
			}
			if got.Apply.Target != applied || got.Apply.Approved != tc.number || got.Rejudge != tc.rejudge {
				t.Errorf("held = %+v, want %d of the applied revision, rejudge %v", got, tc.number, tc.rejudge)
			}
		})
	}
}

// A bigger number approved whose call did not record an answer is applied, not the applied one.
func TestARefusalKeepsTheApprovedNumberOfAnUnknownAnswer(t *testing.T) {
	t.Parallel()
	revision := newRevision()
	in := rolling(deployment.AppliedGroup{Target: revision, Replicas: 120, Approved: 120}, revision)
	in.Approved, in.ApprovedRevision = 100, &revision
	in.Applied = &deployment.AppliedGroup{Target: revision, Replicas: 10, Approved: 10}
	got, ok, err := deployment.PlanHeld(in)
	if err != nil || !ok || got.Apply.Replicas != 100 || got.Apply.Approved != 100 {
		t.Errorf("held = %+v, %v, %v, want 100", got.Apply, ok, err)
	}
}

func TestARefusedRevertIsJudgedWithTheCurrentRevision(t *testing.T) {
	t.Parallel()
	a, b := newRevision(), newRevision()
	held := deployment.HeldApply{Apply: deployment.AppliedGroup{Target: b, Replicas: 3, Approved: 5}, Held: true}
	got, ok, err := deployment.PlanRevert(rolling(deployment.AppliedGroup{Target: a, Replicas: 4}, a), held)
	if err != nil || !ok || got.Apply.Target != a || got.Apply.Approved != 3 || !got.Rejudge || !got.Held {
		t.Errorf("revert = %+v, %v, want 3 of the current revision", got, ok)
	}
	if _, ok, _ := deployment.PlanRevert(rolling(deployment.AppliedGroup{Target: b}, a), held); ok {
		t.Error("a request of another revision reverts")
	}
}

func TestAnApprovedRevertIsResumedWithoutAJudgement(t *testing.T) {
	t.Parallel()
	a, b := newRevision(), newRevision()
	in := rolling(deployment.AppliedGroup{Target: a, Replicas: 10, Approved: 10}, a)
	in.Approved, in.ApprovedRevision = 3, &a
	in.Applied = &deployment.AppliedGroup{Target: b, Replicas: 3, Approved: 5}
	got, ok, err := deployment.PlanResumedRevert(in)
	if err != nil || !ok || got.Apply.Target != a || got.Apply.Replicas != 3 || got.Apply.Approved != 3 || !got.Held || got.Rejudge {
		t.Errorf("resumed = %+v, %v, %v, want 3 of the current revision", got, ok, err)
	}
	in.ApprovedRevision = &b
	if _, ok, err := deployment.PlanResumedRevert(in); ok || err != nil {
		t.Errorf("a revert that was not approved is resumed: %v, %v", ok, err)
	}
}

func TestADecreaseDuringAReplacementLowersWhatIsKept(t *testing.T) {
	t.Parallel()
	previous := &deployment.PreviousApproval{Replicas: 10}
	if got := deployment.LowerPrevious(previous, 4); got.Replicas != 4 || previous.Replicas != 10 {
		t.Errorf("lowered = %+v of %+v, want 4 with the given one kept", got, previous)
	}
	if got := deployment.LowerPrevious(previous, 20); got.Replicas != 10 {
		t.Errorf("lowered = %+v, want 10", got)
	}
}

func TestAReplacementKeepsWhatWasApprovedOfTheCurrentRevision(t *testing.T) {
	t.Parallel()
	a, b, c := newRevision(), newRevision(), newRevision()
	first := deployment.ReplacedApproval(deployment.Replacement{
		Current: &a, Target: b, Replicas: 10, Approved: 10,
		Record: deployment.EnvironmentGroupRecord{ApprovedRevision: &a, ApprovedDeviceMemory: 80},
	})
	want := deployment.PreviousApproval{Revision: a, Replicas: 10, DeviceMemory: 80}
	if first == nil || *first != want {
		t.Fatalf("previous = %+v, want %+v", first, want)
	}
	again := deployment.ReplacedApproval(deployment.Replacement{
		Current: &a, Target: c, Replicas: 20, Approved: 6,
		Record: deployment.EnvironmentGroupRecord{ApprovedRevision: &b, ApprovedSurge: 2, Previous: first},
	})
	if again == nil || *again != want {
		t.Errorf("previous after another replacement = %+v, want %+v", again, want)
	}
	none := deployment.Replacement{Current: &a, Target: a, Record: deployment.EnvironmentGroupRecord{ApprovedRevision: &a}}
	if got := deployment.ReplacedApproval(none); got != nil {
		t.Errorf("previous with no replacement = %+v, want none", got)
	}
}

func TestPlanNumber(t *testing.T) {
	target, other := newRevision(), newRevision()
	// number is a group: what is applied, approved and asked for.
	type number struct{ applied, approved, surge, asked int32 }
	type plan struct {
		replicas, approved int32
		call, raise, lower bool
	}
	for _, tc := range []struct {
		name            string
		number          number
		waiting, failed bool
		// wanted, current and judged are target unless set.
		wanted, current, judged *deploymententity.RevisionID
		want                    plan
	}{
		{name: "a decrease of a refused content", number: number{applied: 4, approved: 4, asked: 3}, want: plan{replicas: 3, approved: 3, call: true}},
		{name: "a decrease to none", number: number{applied: 4, approved: 4}, want: plan{call: true}},
		{name: "no increase of a refused content", number: number{applied: 4, approved: 4, asked: 5}, want: plan{replicas: 4, approved: 4}},
		{name: "an increase of a waiting content", number: number{applied: 4, approved: 4, asked: 5}, waiting: true,
			want: plan{replicas: 5, approved: 5, call: true, raise: true}},
		{name: "more than a decrease whose call failed approved", number: number{applied: 5, approved: 2, asked: 4}, failed: true,
			want: plan{replicas: 2, approved: 2, call: true}},
		{name: "more than it approved while waiting is an increase", number: number{applied: 5, approved: 2, asked: 4}, waiting: true, failed: true,
			want: plan{replicas: 4, approved: 4, call: true, raise: true}},
		{name: "back after an increase whose call failed", number: number{applied: 3, approved: 5, asked: 3},
			want: plan{replicas: 3, approved: 3, call: true}},
		{name: "the same number after a failed call", number: number{applied: 3, approved: 3, asked: 3}, failed: true,
			want: plan{replicas: 3, approved: 3, call: true}},
		{name: "the surge of an ended replacement", number: number{applied: 3, approved: 5, surge: 2, asked: 3},
			want: plan{replicas: 3, approved: 3, lower: true}},
		{name: "the surge of a running replacement stays", number: number{applied: 3, approved: 5, surge: 2, asked: 3}, current: &other,
			want: plan{replicas: 3, approved: 5}},
		{name: "a decrease while another revision is asked", number: number{applied: 5, approved: 5, asked: 3}, wanted: &other,
			want: plan{replicas: 3, approved: 3, call: true}},
		{name: "no increase while another revision is asked", number: number{applied: 3, approved: 3, asked: 5}, wanted: &other, waiting: true,
			want: plan{replicas: 3, approved: 3}},
		{name: "a second decrease whose sum stays", number: number{applied: 5, approved: 5, surge: 1, asked: 3}, current: &other,
			want: plan{replicas: 3, approved: 5, call: true}},
		{name: "a revert approved with its surge and not answered", number: number{applied: 5, approved: 4, surge: 2, asked: 4}, failed: true,
			wanted: &other, current: &other, judged: &other, want: plan{replicas: 2, approved: 4, call: true}},
		{name: "an increase not answered and then another target", number: number{applied: 3, approved: 5, asked: 3}, wanted: &other,
			want: plan{replicas: 3, approved: 3, call: true}},
		{name: "an approved increase while another revision is asked", number: number{applied: 3, approved: 5, asked: 5}, wanted: &other,
			want: plan{replicas: 5, approved: 5, call: true}},
		{name: "the approval of another revision raises nothing", number: number{applied: 3, approved: 10, asked: 12}, judged: &other,
			want: plan{replicas: 3, approved: 3}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			or := func(r *deploymententity.RevisionID) *deploymententity.RevisionID {
				if r == nil {
					return &target
				}
				return r
			}
			got := deployment.PlanNumber(deployment.HeldGroup{
				Wanted:  deployment.AppliedGroup{Target: *or(tc.wanted), Replicas: tc.number.asked, Dependencies: "changed"},
				Applied: &deployment.AppliedGroup{Target: target, MaxSurge: 2, Replicas: tc.number.applied, Dependencies: "applied"},
				Current: or(tc.current), ApprovedRevision: or(tc.judged),
				Approved: tc.number.approved, ApprovedSurge: tc.number.surge, Failed: tc.failed,
			}, tc.waiting)
			a := got.Apply
			if (plan{a.Replicas, a.Approved, got.Call, got.Raise, got.Lower}) != tc.want || a.Target != target || a.Dependencies != "applied" ||
				a.MaxSurge != min(2, max(a.Approved-a.Replicas, 0)) {
				t.Errorf("plan = %+v, want %+v", got, tc.want)
			}
		})
	}
	if got := deployment.PlanNumber(deployment.HeldGroup{}, true); got.Call || got.Lower {
		t.Errorf("a group never applied: %+v", got)
	}
	unjudged := deployment.HeldGroup{
		Wanted:  deployment.AppliedGroup{Target: target, Replicas: 3},
		Applied: &deployment.AppliedGroup{Target: target, Replicas: 3},
	}
	if got := deployment.PlanNumber(unjudged, false); got.Call || got.Apply.Replicas != 3 {
		t.Errorf("a group with no approval kept: %+v", got)
	}
}

func TestApprovedMemory(t *testing.T) {
	approved, other := newRevision(), newRevision()
	record := deployment.EnvironmentGroupRecord{ApprovedRevision: &approved, ApprovedDeviceMemory: 40}
	for _, tc := range []struct {
		name   string
		record deployment.EnvironmentGroupRecord
		target deploymententity.RevisionID
		memory int64
		ok     bool
	}{
		{name: "the approved revision", record: record, target: approved, memory: 40, ok: true},
		{name: "another revision", record: record, target: other},
		{name: "nothing approved", target: approved},
	} {
		if memory, ok := tc.record.ApprovedMemory(tc.target); memory != tc.memory || ok != tc.ok {
			t.Errorf("%s: %d, %v, want %d, %v", tc.name, memory, ok, tc.memory, tc.ok)
		}
	}
}

// No apply sends a surge that its approved number does not hold.
func TestASurgeStaysWithinTheApprovedNumber(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		in, want deployment.AppliedGroup
	}{
		"approved with the number": {
			in:   deployment.AppliedGroup{Replicas: 3, Approved: 5, MaxSurge: 2, MaxUnavailable: 1},
			want: deployment.AppliedGroup{Replicas: 3, Approved: 5, MaxSurge: 2, MaxUnavailable: 1},
		},
		"partly approved": {
			in:   deployment.AppliedGroup{Replicas: 3, Approved: 4, MaxSurge: 2},
			want: deployment.AppliedGroup{Replicas: 3, Approved: 4, MaxSurge: 1},
		},
		"nothing replaced": {
			in:   deployment.AppliedGroup{Replicas: 3, Approved: 3, MaxSurge: 2},
			want: deployment.AppliedGroup{Replicas: 3, Approved: 3, MaxUnavailable: 1},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got := tc.in.WithinApproval(); got != tc.want {
				t.Errorf("apply = %+v, want %+v", got, tc.want)
			}
		})
	}
}

// A way back whose surge the usage limits refused keeps the number alone and sends none.
func TestARefusedRevertSendsNoSurge(t *testing.T) {
	t.Parallel()
	a, b := newRevision(), newRevision()
	held := deployment.HeldApply{Apply: deployment.AppliedGroup{Target: b, Replicas: 3, Approved: 5, MaxSurge: 2}, Held: true}
	way := rolling(deployment.AppliedGroup{Target: a, Replicas: 4}, a)
	way.Settings, way.Approved = []byte(`{"max_surge": {"count": 2}}`), 5
	kept, ok, err := deployment.PlanRevert(way, held)
	if err != nil || !ok || kept.Apply.MaxSurge != 2 || kept.Apply.Approved != 5 {
		t.Errorf("revert = %+v, %v, %v, want the approved surge of 2", kept.Apply, ok, err)
	}
	// Only the number is sent when the limits refuse the surge.
	got := kept.WithoutSurge()
	if got.Apply.MaxSurge != 0 || got.Apply.MaxUnavailable < 1 || got.Apply.Approved != 3 {
		t.Errorf("revert = %+v, %v, want no surge", got.Apply, ok)
	}
	in := rolling(deployment.AppliedGroup{Target: a, Replicas: 10, Approved: 10, MaxSurge: 3}, a)
	in.Approved, in.ApprovedRevision = 3, &a
	in.Applied = &deployment.AppliedGroup{Target: b, Replicas: 3, Approved: 5, MaxSurge: 2}
	resumed, ok, err := deployment.PlanResumedRevert(in)
	if err != nil || !ok || resumed.Apply.MaxSurge != 0 || resumed.Apply.MaxUnavailable < 1 {
		t.Errorf("resumed = %+v, %v, %v, want no surge", resumed.Apply, ok, err)
	}
}

// The way back replaces replicas from the moment the other revision was sent until no replica of
// it is reported.
func TestAGroupReplacesWhileAnotherRevisionMayRun(t *testing.T) {
	t.Parallel()
	a, b := newRevision(), newRevision()
	applied := func(v deploymententity.RevisionID) *deployment.AppliedGroup {
		return &deployment.AppliedGroup{Target: v}
	}
	for name, tc := range map[string]struct {
		record deployment.EnvironmentGroupRecord
		in     deployment.Replacing
		want   bool
	}{
		"nothing else":       {record: deployment.EnvironmentGroupRecord{Applied: applied(a), ApplyingTarget: &a}, in: deployment.Replacing{Target: a, Current: &a}},
		"first apply":        {in: deployment.Replacing{Target: a}},
		"another current":    {in: deployment.Replacing{Target: b, Current: &a}, want: true},
		"the other accepted": {record: deployment.EnvironmentGroupRecord{Applied: applied(b)}, in: deployment.Replacing{Target: a, Current: &a}, want: true},
		"the other sent":     {record: deployment.EnvironmentGroupRecord{Applied: applied(a), ApplyingTarget: &b}, in: deployment.Replacing{Target: a, Current: &a}, want: true},
		"the other reported": {record: deployment.EnvironmentGroupRecord{Applied: applied(a)}, in: deployment.Replacing{Target: a, Current: &a, Others: true}, want: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got := tc.record.Replaces(tc.in); got != tc.want {
				t.Errorf("replaces = %v, want %v", got, tc.want)
			}
		})
	}
}

// A revert approved with its surge is sent again with it.
func TestAResumedRevertKeepsItsApprovedSurge(t *testing.T) {
	t.Parallel()
	a, b := newRevision(), newRevision()
	in := rolling(deployment.AppliedGroup{Target: a, Replicas: 4, Approved: 5, MaxSurge: 1}, a)
	in.Settings, in.Approved, in.ApprovedRevision = []byte(`{"max_surge": {"count": 1}}`), 5, &a
	in.Applied = &deployment.AppliedGroup{Target: b, Replicas: 4, Approved: 5}
	got, ok, err := deployment.PlanResumedRevert(in)
	if err != nil || !ok || got.Apply.Replicas != 4 || got.Apply.Approved != 5 || got.Apply.MaxSurge != 1 {
		t.Errorf("resumed = %+v, %v, %v, want 4 with a surge of 1", got.Apply, ok, err)
	}
}

func TestADeletionPassKeepsTheMarkAsItFoundIt(t *testing.T) {
	t.Parallel()
	read, later := time.Unix(100, 0), time.Unix(200, 0)
	due := deployment.DueGroupDeletion{ApplyingAt: read}
	for name, tc := range map[string]struct {
		record    deployment.EnvironmentGroupRecord
		result    deployment.GroupDeletionResult
		unchanged bool
		state     string
		asked     bool
	}{
		"failed":                   {record: deployment.EnvironmentGroupRecord{ApplyingAt: read}, unchanged: true, state: deployment.EnvironmentGroupDeleting},
		"asked":                    {record: deployment.EnvironmentGroupRecord{ApplyingAt: read}, result: deployment.GroupDeletionAsked, unchanged: true, state: deployment.EnvironmentGroupDeleting, asked: true},
		"an apply began meanwhile": {record: deployment.EnvironmentGroupRecord{ApplyingAt: later}, result: deployment.GroupDeletionAsked, state: deployment.EnvironmentGroupApplying},
		"failed after an apply":    {record: deployment.EnvironmentGroupRecord{ApplyingAt: later}, result: deployment.GroupDeletionFailed, state: deployment.EnvironmentGroupApplying},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got := due.Unchanged(tc.record); got != tc.unchanged {
				t.Errorf("unchanged = %v, want %v", got, tc.unchanged)
			}
			kept, state := due.Kept(tc.record, tc.result, later)
			if state != tc.state || (kept.DeleteRequestedAt != nil) != tc.asked {
				t.Errorf("kept = %+v, %s, want %s, asked %v", kept, state, tc.state, tc.asked)
			}
		})
	}
}

// A decrease that keeps the approved sum leaves the surge the sum holds, so that the next
// judgement sends nothing.
func TestAHeldDecreaseKeepsTheSurgeOfItsSum(t *testing.T) {
	t.Parallel()
	a, b := newRevision(), newRevision()
	approved, surge := deployment.KeptApproval(5, deployment.AppliedGroup{Target: b, Replicas: 3, Approved: 5})
	if approved != 5 || surge != 2 {
		t.Fatalf("kept = %d with a surge of %d, want 5 with 2", approved, surge)
	}
	again := deployment.PlanNumber(deployment.HeldGroup{
		Wanted:  deployment.AppliedGroup{Target: b, Replicas: 3},
		Applied: &deployment.AppliedGroup{Target: b, Replicas: 3, Approved: 5, MaxSurge: 2},
		Current: &a, ApprovedRevision: &b, Approved: approved, ApprovedSurge: surge,
	}, false)
	if again.Call || again.Lower {
		t.Errorf("second judgement = %+v, want nothing to send", again)
	}
}

// An increase refused during a way back keeps the approved surge while replicas of the other
// revision are reported.
func TestARefusedIncreaseDuringARevertKeepsItsSurge(t *testing.T) {
	t.Parallel()
	a := newRevision()
	in := rolling(deployment.AppliedGroup{Target: a, Replicas: 3}, a)
	in.Settings, in.Approved, in.ApprovedRevision, in.ApprovedSurge = []byte(`{"max_surge": {"count": 1}}`), 2, &a, 1
	in.Applied = &deployment.AppliedGroup{Target: a, Replicas: 1, Approved: 2, MaxSurge: 1}
	in.Others = true
	got, ok, err := deployment.PlanHeld(in)
	if err != nil || !ok || got.Apply.Replicas != 1 || got.Apply.Approved != 2 || got.Apply.MaxSurge != 1 {
		t.Errorf("held = %+v, %v, %v, want 1 replica with a surge of 1 and 2 approved", got.Apply, ok, err)
	}
}

// A replica of a deployment of one keeps serving when an increase is refused while the answer of
// a call with another revision is missing.
func TestARefusedIncreaseWithAnUnansweredRevisionKeepsItsSurge(t *testing.T) {
	t.Parallel()
	a, b := newRevision(), newRevision()
	in := rolling(deployment.AppliedGroup{Target: b, Replicas: 2}, a)
	in.Settings = []byte(`{"max_surge": {"count": 1}, "max_unavailable": {"count": 0}}`)
	in.Applied = &deployment.AppliedGroup{Target: a, Replicas: 1, Approved: 1}
	in.Approved, in.ApprovedRevision, in.ApprovedSurge, in.Sending = 2, &b, 1, &b
	got, ok, err := deployment.PlanHeld(in)
	if err != nil || !ok || got.Apply.Replicas != 1 || got.Apply.MaxSurge != 1 || got.Apply.MaxUnavailable != 0 || got.Apply.Approved != 2 || !got.Rejudge {
		t.Errorf("held = %+v, %v, %v, want 1 replica with a surge of 1", got, ok, err)
	}
}

// A way back with a raised and refused number keeps the surge the approved number holds.
func TestARevertOfOneReplicaKeepsItsSurge(t *testing.T) {
	t.Parallel()
	a, b := newRevision(), newRevision()
	in := rolling(deployment.AppliedGroup{Target: a, Replicas: 2}, a)
	in.Settings, in.Approved, in.ApprovedRevision = []byte(`{"max_surge": {"count": 1}, "max_unavailable": {"count": 0}}`), 2, &b
	held := deployment.HeldApply{Apply: deployment.AppliedGroup{Target: b, Replicas: 1, Approved: 2, MaxSurge: 1}, Held: true}
	got, ok, err := deployment.PlanRevert(in, held)
	if err != nil || !ok || got.Apply.Target != a || got.Apply.MaxSurge != 1 || got.Apply.MaxUnavailable != 0 || got.Apply.Approved != 2 {
		t.Errorf("revert = %+v, %v, %v, want a surge of 1", got.Apply, ok, err)
	}
}

// A way back keeps the device memory of the revision it leaves, also when judged again.
func TestAReplacementLeftBehindKeepsItsDeviceMemory(t *testing.T) {
	t.Parallel()
	a, b := newRevision(), newRevision()
	record := deployment.EnvironmentGroupRecord{ApprovedRevision: &b, ApprovedDeviceMemory: 24}
	in := deployment.Replacement{Current: &a, Target: a, Replicas: 3, Approved: 4, Record: record}
	left := deployment.ReplacedApproval(in)
	if left == nil || left.Revision != b || left.DeviceMemory != 24 || left.Replicas != 0 {
		t.Fatalf("left = %+v, want the memory of the revision left", left)
	}
	in.Record = deployment.EnvironmentGroupRecord{ApprovedRevision: &a, ApprovedDeviceMemory: 80, Previous: left}
	if again := deployment.ReplacedApproval(in); again == nil || again.Revision != b || again.DeviceMemory != 24 {
		t.Errorf("again = %+v, want it kept", again)
	}
}

// The surge stays while the replicas of the other revision are reported, also once the applied
// one is not the wanted one.
func TestARefusedIncreaseKeepsItsSurgeWhileAnotherRevisionIsReported(t *testing.T) {
	t.Parallel()
	a, b := newRevision(), newRevision()
	in := rolling(deployment.AppliedGroup{Target: b, Replicas: 2}, a)
	in.Settings = []byte(`{"max_surge": {"count": 1}, "max_unavailable": {"count": 0}}`)
	in.Applied = &deployment.AppliedGroup{Target: a, Replicas: 1, Approved: 2, MaxSurge: 1}
	in.Approved, in.ApprovedRevision, in.ApprovedSurge, in.OthersApplied = 2, &a, 1, true
	got, ok, err := deployment.PlanHeld(in)
	if err != nil || !ok || got.Apply.MaxSurge != 1 || got.Apply.Approved != 2 {
		t.Errorf("held = %+v, %v, %v, want a surge of 1 and 2 approved", got.Apply, ok, err)
	}
}

// A way back approved with a surge is sent again with its replicas, the surge beside them.
func TestAResumedRevertKeepsItsSurgeOutOfTheNumber(t *testing.T) {
	t.Parallel()
	a, b := newRevision(), newRevision()
	in := rolling(deployment.AppliedGroup{Target: a, Replicas: 10}, a)
	in.Settings = []byte(`{"max_surge": {"count": 1}}`)
	in.Applied = &deployment.AppliedGroup{Target: b, Replicas: 3, Approved: 4, MaxSurge: 1}
	in.Approved, in.ApprovedRevision, in.ApprovedSurge = 4, &a, 1
	got, ok, err := deployment.PlanResumedRevert(in)
	if err != nil || !ok || got.Apply.Replicas != 3 || got.Apply.MaxSurge != 1 || got.Apply.Approved != 4 {
		t.Errorf("resumed = %+v, %v, %v, want 3 replicas and a surge of 1", got.Apply, ok, err)
	}
}

// An accepted way back is a replacement until a report asked past it; an apply of the same target
// does not start that again, and with no report a lower number and a way back are still planned.
func TestAnAcceptedChangeOfRevisionTurnsTheGroupOnce(t *testing.T) {
	t.Parallel()
	a, b := newRevision(), newRevision()
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	record := deployment.EnvironmentGroupRecord{Applied: &deployment.AppliedGroup{Target: a, Replicas: 2}, Sending: &b}
	record = record.Accept(deployment.AppliedGroup{Target: a, Replicas: 2}, at)
	if record.TurnedAt == nil || !record.Turning(time.Second) {
		t.Fatalf("record = %+v, want it turning", record)
	}
	replacing := deployment.Replacing{Target: a, Current: &a, Turning: record.Turning(time.Second)}
	if !record.Replaces(replacing) {
		t.Error("a turning group replaces nothing")
	}
	again := record.Accept(deployment.AppliedGroup{Target: a, Replicas: 2, MaxSurge: 1}, at.Add(time.Minute))
	if !again.TurnedAt.Equal(at) {
		t.Errorf("turned at %v, want %v", again.TurnedAt, at)
	}
	reported := at.Add(2 * time.Second)
	again.TurnSeenAt = &reported
	if again.Turning(time.Second) {
		t.Error("a report past the call leaves the group turning")
	}

	in := rolling(deployment.AppliedGroup{Target: a, Replicas: 1}, a)
	in.Applied = &deployment.AppliedGroup{Target: a, Replicas: 2, Approved: 3, MaxSurge: 1}
	in.Approved, in.ApprovedRevision, in.ApprovedSurge, in.Turning = 3, &a, 1, true
	if plan := deployment.PlanNumber(in, false); !plan.Call || plan.Apply.Replicas != 1 || plan.Apply.Approved != 2 {
		t.Errorf("number = %+v, want 1 replica with its surge", plan)
	}
	in.Current, in.Wanted.Target, in.Applied.Target, in.ApprovedRevision = &b, b, a, &a
	held := deployment.HeldApply{Apply: deployment.AppliedGroup{Target: a, Replicas: 1}, Held: true}
	if got, ok, err := deployment.PlanRevert(in, held); err != nil || !ok || got.Apply.Target != b {
		t.Errorf("revert = %+v, %v, %v, want the current revision", got.Apply, ok, err)
	}
}

// A mark whose group may have been deleted is applied again.
func TestALostGroupIsDue(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	want := deployment.AppliedGroup{Target: newRevision(), Replicas: 1, At: at}
	record := deployment.EnvironmentGroupRecord{Applied: &want, ApplyingAt: at}
	if record.Due(want, time.Hour) {
		t.Fatal("an applied group is due")
	}
	if !record.Lost(at.Add(time.Second)).Due(want, time.Hour) {
		t.Error("a lost group is not due")
	}
}

// A number sent again without a judgement records no more surge than the approval of that
// revision holds, also when the applied steps have a bigger one.
func TestAPlannedNumberStaysWithinTheApprovedSurge(t *testing.T) {
	t.Parallel()
	a, b := newRevision(), newRevision()
	for name, tc := range map[string]struct{ approvedSurge, approved, want int32 }{
		"approved with no surge":  {approvedSurge: 0, approved: 3, want: 3},
		"approved with less":      {approvedSurge: 1, approved: 4, want: 4},
		"approved with the steps": {approvedSurge: 2, approved: 5, want: 5},
	} {
		in := rolling(deployment.AppliedGroup{Target: b, Replicas: 3}, a)
		in.Applied = &deployment.AppliedGroup{Target: a, Replicas: 3, Approved: 5, MaxSurge: 2}
		in.Approved, in.ApprovedRevision, in.ApprovedSurge, in.Failed = tc.approved, &a, tc.approvedSurge, true
		in.Others, in.OthersApplied = true, true
		if plan := deployment.PlanNumber(in, false); plan.Apply.Approved != tc.want || plan.Apply.MaxSurge != tc.approvedSurge {
			t.Errorf("%s: number = %+v, want %d approved", name, plan.Apply, tc.want)
		}
	}
}
