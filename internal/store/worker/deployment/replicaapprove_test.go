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

func TestADeferredRefusalJudgesNoOtherRevision(t *testing.T) {
	old := entity.NewFieldID[deploymententity.RevisionKind](uuid.Must(uuid.NewV7()))
	next := entity.NewFieldID[deploymententity.RevisionKind](uuid.Must(uuid.NewV7()))
	w := wantedGroup{apply: deployment.AppliedGroup{Target: next, Replicas: 2, Approved: 2}}
	w.record.ApprovedRevision = &next
	w.record.Applied = &deployment.AppliedGroup{Target: old, Replicas: 2, Approved: 2}
	s := &Store{applyRecheck: time.Minute}
	_, due, err := s.asked(sqlgen.EnvironmentGroupsRow{ApprovedReplicaCount: 10, Deferred: true, FailureCode: deployment.CodeGroupLimit}, w)
	if err != nil || due {
		t.Errorf("asked = %v, %v, want nothing while the refusal backs off", due, err)
	}
}

func TestAHeldApplyWaitsTheRecheckAfterAFailedCall(t *testing.T) {
	now := time.Unix(1000, 0)
	s := &Store{applyRecheck: time.Minute}
	next := deployment.HeldApply{Apply: deployment.AppliedGroup{Replicas: 2, At: now}, Held: true}
	failed := now.Add(-time.Second)
	record := deployment.EnvironmentGroupRecord{Applied: &deployment.AppliedGroup{Replicas: 3, At: now}, HeldFailure: &deployment.HeldFailure{At: failed}}
	if s.due(record, next, now) {
		t.Error("due right after the failed call")
	}
	if !s.due(record, next, now.Add(time.Minute)) {
		t.Error("not due after the recheck")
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

func TestADeferredContentRefusalSendsADecreaseAlone(t *testing.T) {
	target := entity.NewFieldID[deploymententity.RevisionKind](uuid.Must(uuid.NewV7()))
	now := time.Now()
	s := &Store{applyRecheck: time.Minute}
	for _, code := range []string{deployment.CodeGroupWaiting, deployment.CodeGroupRefused} {
		for _, tc := range []struct {
			name   string
			asked  int32
			failed *deployment.HeldFailure
			due    bool
		}{
			{name: "a decrease", asked: 1, due: true},
			{name: "the same number", asked: 2},
			{name: "an increase", asked: 3},
			{name: "a decrease right after a failed call", asked: 1, failed: &deployment.HeldFailure{At: now}},
			{name: "the same number after an older failed call", asked: 2, failed: &deployment.HeldFailure{At: now.Add(-time.Hour)}, due: true},
		} {
			w := wantedGroup{apply: deployment.AppliedGroup{Target: target, Replicas: tc.asked, Approved: tc.asked, At: now}}
			w.record.Applied = &deployment.AppliedGroup{Target: target, Replicas: 2, Approved: 2, At: now}
			w.record.HeldFailure = tc.failed
			_, due, err := s.asked(sqlgen.EnvironmentGroupsRow{ApprovedReplicaCount: 2, Deferred: true, FailureCode: code}, w)
			if err != nil || due != tc.due {
				t.Errorf("%s, %s: due = %v, %v, want %v", code, tc.name, due, err, tc.due)
			}
		}
	}
}
