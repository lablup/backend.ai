package workerdeployment

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	deploymententity "github.com/lablup/backend.ai/internal/domain/entity/deployment"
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
				w.record.Applied = &deployment.AppliedGroup{Target: target}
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
