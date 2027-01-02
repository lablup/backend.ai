package workerdeployment

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/container"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	deploymententity "github.com/lablup/backend.ai/internal/domain/entity/deployment"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/deployment/internal/sqlgen"
)

func TestARefusedIncreaseRunsOnTheApprovedNumber(t *testing.T) {
	revision, other := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	target := entity.NewFieldID[deploymententity.RevisionKind](revision)
	now := time.Unix(1000, 0)
	// held is a group approved for stored replicas whose apply of approved replicas was refused.
	type group struct {
		stored, asked, surge int32
		current              uuid.UUID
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
			row := sqlgen.EnvironmentGroupsRow{
				ApprovedReplicaCount: tc.in.stored, Strategy: deployment.StrategyRolling, StrategySettings: []byte(`{}`),
				TargetRevisionID:  uuid.NullUUID{UUID: revision, Valid: true},
				CurrentRevisionID: uuid.NullUUID{UUID: tc.in.current, Valid: true},
			}
			w := wantedGroup{apply: deployment.AppliedGroup{Target: target, Replicas: tc.in.asked, MaxSurge: tc.in.surge, At: now}}
			if tc.in.applied {
				// The group runs 3 replicas, with a surge of 1 while a revision replaces another.
				running := deployment.AppliedGroup{Target: target, Replicas: 3, Approved: 3, MaxSurge: 1}
				if tc.in.current != revision {
					running.Approved = 4
				}
				if tc.in.stored == 1 {
					running = deployment.AppliedGroup{Target: target, Replicas: 1, Approved: 1}
				}
				w.record.Applied, w.record.ApprovedRevision = &running, &target
			}
			got, ok, err := limited(row, w)
			if err != nil {
				t.Fatal(err)
			}
			if ok != (tc.held > 0) {
				t.Fatalf("applied = %v, want %v", ok, tc.held > 0)
			}
			if !ok {
				return
			}
			a := got.apply
			// While a revision replaces another one the surge stays within the approved number.
			over := tc.in.current != revision && a.Replicas+a.MaxSurge > tc.held
			if !got.held || over || a.Replicas != tc.number || a.Approved != tc.held {
				t.Errorf("apply = %+v, held = %v, want %d replicas, approved %d", a, got.held, tc.number, tc.held)
			}
		})
	}
}

func TestARefusedRevisionRunsOnTheAppliedOne(t *testing.T) {
	old, next := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	applied := entity.NewFieldID[deploymententity.RevisionKind](old)
	asked := entity.NewFieldID[deploymententity.RevisionKind](next)
	row := sqlgen.EnvironmentGroupsRow{
		ApprovedReplicaCount: 2, Strategy: deployment.StrategyRolling, StrategySettings: []byte(`{}`),
		TargetRevisionID:  uuid.NullUUID{UUID: next, Valid: true},
		CurrentRevisionID: uuid.NullUUID{UUID: old, Valid: true},
		LimitDeferred:     true,
	}
	cases := map[string]struct {
		approved *deploymententity.RevisionID
		number   int32
		rejudge  bool
	}{
		"the applied revision is the approved one": {approved: &applied, number: 2},
		"another revision was approved":            {approved: &asked, number: 10, rejudge: true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			w := wantedGroup{apply: deployment.AppliedGroup{Target: asked, Replicas: 12, Approved: 12}}
			w.record.Applied = &deployment.AppliedGroup{Target: applied, Replicas: 10, Approved: 10}
			w.record.ApprovedRevision = tc.approved
			got, ok, err := limited(row, w)
			if err != nil || !ok {
				t.Fatalf("limited = %v, %v", ok, err)
			}
			if got.apply.Target != applied || got.apply.Approved != tc.number || got.rejudge != tc.rejudge {
				t.Errorf("limited = %+v, want %d of the applied revision, rejudge %v", got, tc.number, tc.rejudge)
			}
		})
	}
}

func TestADeferredRefusalJudgesNoOtherRevision(t *testing.T) {
	old := entity.NewFieldID[deploymententity.RevisionKind](uuid.Must(uuid.NewV7()))
	next := entity.NewFieldID[deploymententity.RevisionKind](uuid.Must(uuid.NewV7()))
	w := wantedGroup{apply: deployment.AppliedGroup{Target: next, Replicas: 2, Approved: 2}}
	w.record.ApprovedRevision = &next
	w.record.Applied = &deployment.AppliedGroup{Target: old, Replicas: 2, Approved: 2}
	s := &Store{applyRecheck: time.Minute}
	_, due, err := s.asked(sqlgen.EnvironmentGroupsRow{ApprovedReplicaCount: 10, LimitDeferred: true}, w)
	if err != nil || due {
		t.Errorf("asked = %v, %v, want nothing while the refusal backs off", due, err)
	}
}

// A bigger number approved whose call did not record an answer is applied, not the applied one.
func TestARefusalKeepsTheApprovedNumberOfAnUnknownAnswer(t *testing.T) {
	revision := uuid.Must(uuid.NewV7())
	target := entity.NewFieldID[deploymententity.RevisionKind](revision)
	row := sqlgen.EnvironmentGroupsRow{
		ApprovedReplicaCount: 100, Strategy: deployment.StrategyRolling, StrategySettings: []byte(`{}`),
		TargetRevisionID: uuid.NullUUID{UUID: revision, Valid: true}, CurrentRevisionID: uuid.NullUUID{UUID: revision, Valid: true},
	}
	w := wantedGroup{apply: deployment.AppliedGroup{Target: target, Replicas: 120, Approved: 120}}
	w.record.ApprovedRevision = &target
	w.record.Applied = &deployment.AppliedGroup{Target: target, Replicas: 10, Approved: 10}
	got, ok, err := limited(row, w)
	if err != nil || !ok || got.apply.Replicas != 100 || got.apply.Approved != 100 {
		t.Errorf("limited = %+v, %v, %v, want 100", got.apply, ok, err)
	}
}

func TestARefusedRevertIsJudgedWithTheCurrentRevision(t *testing.T) {
	a := entity.NewFieldID[deploymententity.RevisionKind](uuid.Must(uuid.NewV7()))
	b := entity.NewFieldID[deploymententity.RevisionKind](uuid.Must(uuid.NewV7()))
	row := sqlgen.EnvironmentGroupsRow{CurrentRevisionID: uuid.NullUUID{UUID: a.UUID(), Valid: true}}
	held := effective{apply: deployment.AppliedGroup{Target: b, Replicas: 3, Approved: 5}, held: true}
	got, ok := reverted(row, wantedGroup{apply: deployment.AppliedGroup{Target: a, Replicas: 4}}, held)
	if !ok || got.apply.Target != a || got.apply.Approved != 3 || !got.rejudge || !got.held {
		t.Errorf("reverted = %+v, %v, want 3 of the current revision", got, ok)
	}
	if _, ok := reverted(row, wantedGroup{apply: deployment.AppliedGroup{Target: b}}, held); ok {
		t.Error("a request of another revision reverts")
	}
}

func TestADecreaseDuringAReplacementLowersWhatIsKept(t *testing.T) {
	previous := &deployment.PreviousApproval{Replicas: 10}
	if got := lowered(previous, 4); got.Replicas != 4 || previous.Replicas != 10 {
		t.Errorf("lowered = %+v of %+v, want 4 with the given one kept", got, previous)
	}
	if got := lowered(previous, 20); got.Replicas != 10 {
		t.Errorf("lowered = %+v, want 10", got)
	}
}

func TestAHeldApplyWaitsTheRecheckAfterAFailedCall(t *testing.T) {
	now := time.Unix(1000, 0)
	s := &Store{applyRecheck: time.Minute}
	next := effective{apply: deployment.AppliedGroup{Replicas: 2, At: now}, held: true}
	failed := now.Add(-time.Second)
	record := deployment.EnvironmentGroupRecord{Applied: &deployment.AppliedGroup{Replicas: 3, At: now}, HeldFailure: &deployment.HeldFailure{At: failed}}
	if s.due(record, next, now) {
		t.Error("due right after the failed call")
	}
	if !s.due(record, next, now.Add(time.Minute)) {
		t.Error("not due after the recheck")
	}
}

func TestAReplacementKeepsWhatWasApprovedOfTheCurrentRevision(t *testing.T) {
	a := entity.NewFieldID[deploymententity.RevisionKind](uuid.Must(uuid.NewV7()))
	b := entity.NewFieldID[deploymententity.RevisionKind](uuid.Must(uuid.NewV7()))
	c := entity.NewFieldID[deploymententity.RevisionKind](uuid.Must(uuid.NewV7()))
	row := sqlgen.EnvironmentGroupsRow{ApprovedReplicaCount: 10, CurrentRevisionID: uuid.NullUUID{UUID: a.UUID(), Valid: true}}
	first := previousOf(row, deployment.EnvironmentGroupRecord{ApprovedRevision: &a, ApprovedDeviceMemory: 80}, b)
	want := deployment.PreviousApproval{Revision: a, Replicas: 10, DeviceMemory: 80}
	if first == nil || *first != want {
		t.Fatalf("previous = %+v, want %+v", first, want)
	}
	row.ApprovedReplicaCount = 6
	again := previousOf(row, deployment.EnvironmentGroupRecord{ApprovedRevision: &b, ApprovedSurge: 2, Previous: first}, c)
	if again == nil || *again != want {
		t.Errorf("previous after another replacement = %+v, want %+v", again, want)
	}
	if got := previousOf(row, deployment.EnvironmentGroupRecord{ApprovedRevision: &a}, a); got != nil {
		t.Errorf("previous with no replacement = %+v, want none", got)
	}
}

func TestTheDeviceMemoryOfAnApprovalStays(t *testing.T) {
	revision := entity.NewFieldID[deploymententity.RevisionKind](uuid.Must(uuid.NewV7()))
	other := entity.NewFieldID[deploymententity.RevisionKind](uuid.Must(uuid.NewV7()))
	spec := replicagroup.ReplicaGroupSpec{Revisions: []replicagroup.RevisionSpec{{
		Container: container.ContainerSpec{Devices: &container.DeviceRequest{Count: 1, MemoryBytes: 40}},
	}}}
	cases := map[string]struct {
		approved deploymententity.RevisionID
		number   int32
		want     int64
	}{
		"the same revision again": {approved: revision, number: 3, want: 80},
		"more replicas":           {approved: revision, number: 4, want: 40},
		"another revision":        {approved: other, number: 3, want: 40},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			record := deployment.EnvironmentGroupRecord{ApprovedRevision: &tc.approved, ApprovedDeviceMemory: 80}
			got := approvalOf(sqlgen.EnvironmentGroupsRow{ApprovedReplicaCount: 3}, record,
				deployment.AppliedGroup{Target: revision, Approved: tc.number}, spec)
			if got.memory != tc.want {
				t.Errorf("memory = %d, want %d", got.memory, tc.want)
			}
		})
	}
}

// A refused increase never lowers the number the environment already runs.
func TestARefusedIncreaseNeverLowersTheAppliedNumber(t *testing.T) {
	revision, old := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	target := entity.NewFieldID[deploymententity.RevisionKind](revision)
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
				stored := n
				if replacing {
					stored += running.MaxSurge
				}
				row := sqlgen.EnvironmentGroupsRow{
					ApprovedReplicaCount: stored, Strategy: deployment.StrategyRolling, StrategySettings: setting,
					TargetRevisionID:  uuid.NullUUID{UUID: revision, Valid: true},
					CurrentRevisionID: uuid.NullUUID{UUID: current, Valid: true},
				}
				for _, asked := range []int32{n + 1, n + 2, 4 * n, 40} {
					steps, err := deployment.StepsOf(deployment.StrategyRolling, setting, asked)
					if err != nil {
						t.Fatal(err)
					}
					w := wantedGroup{apply: deployment.AppliedGroup{Target: target, Replicas: asked, MaxSurge: steps.MaxSurge, MaxUnavailable: steps.MaxUnavailable}}
					w.record.ApprovedRevision = &target
					w.record.Applied = &deployment.AppliedGroup{
						Target: target, Replicas: n, Approved: stored, MaxSurge: running.MaxSurge, MaxUnavailable: running.MaxUnavailable,
					}
					got, ok, err := limited(row, w)
					if err != nil || !ok {
						t.Fatalf("limited = %v, %v", ok, err)
					}
					a := got.apply
					if a.Replicas != n || a.MaxSurge != running.MaxSurge || a.Approved != stored {
						t.Errorf("%s surge, replacing %v, %d running, %d asked: apply = %d+%d approved %d, want %d+%d approved %d",
							name, replacing, n, asked, a.Replicas, a.MaxSurge, a.Approved, n, running.MaxSurge, stored)
					}
				}
			}
		}
	}
}
