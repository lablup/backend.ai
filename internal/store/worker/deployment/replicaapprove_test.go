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
		"replacing":           {in: group{stored: 4, asked: 6, surge: 2, current: other, applied: true}, number: 2, held: 4},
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
				w.record.Applied, w.record.ApprovedRevision = &deployment.AppliedGroup{Target: target}, &target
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

func TestARevisionOtherThanTheApprovedOneCountsAsAnIncrease(t *testing.T) {
	old := entity.NewFieldID[deploymententity.RevisionKind](uuid.Must(uuid.NewV7()))
	next := entity.NewFieldID[deploymententity.RevisionKind](uuid.Must(uuid.NewV7()))
	w := wantedGroup{apply: deployment.AppliedGroup{Target: next, Replicas: 2, Approved: 2}}
	w.record.ApprovedRevision = &old
	s := &Store{}
	_, ok, err := s.asked(sqlgen.EnvironmentGroupsRow{ApprovedReplicaCount: 10, LimitDeferred: true}, w)
	if err != nil || ok {
		t.Errorf("asked = %v, %v, want nothing while the refusal backs off", ok, err)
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
