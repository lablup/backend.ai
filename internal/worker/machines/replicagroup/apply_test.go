package replicagroupmachine_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
	"github.com/lablup/backend.ai/internal/reconcile"
	replicagroupmachine "github.com/lablup/backend.ai/internal/worker/machines/replicagroup"
)

type applyStore struct {
	replicagroupmachine.ApplyStore
	plans    deployment.GroupApplies
	recorded []deployment.GroupApplyResult
}

func (s *applyStore) PlanApplies(context.Context, deployment.GroupState, []deployment.ReplicaGroupID) (deployment.GroupApplies, error) {
	return s.plans, nil
}

func (s *applyStore) RecordApplies(_ context.Context, _ deployment.GroupState, results []deployment.GroupApplyResult) ([]deployment.ReplicaGroupID, error) {
	s.recorded = results
	var done []deployment.ReplicaGroupID
	for _, r := range results {
		if r.Code == "" {
			done = append(done, r.Apply.Spec.Group)
		}
	}
	return done, nil
}

type applyRuntime struct {
	reply  replicagroup.Reply
	err    error
	scaled []int32
}

func (r *applyRuntime) Apply(context.Context, entity.ExecutionEnvironmentID, replicagroup.ReplicaGroupSpec) (replicagroup.Reply, error) {
	return r.reply, r.err
}

func (r *applyRuntime) Scale(_ context.Context, _ entity.ExecutionEnvironmentID, _ replicagroup.ReplicaGroupID, scale replicagroup.Scale) (replicagroup.Reply, error) {
	r.scaled = append(r.scaled, scale.Fixed.Replicas)
	return replicagroup.Reply{}, nil
}

func TestApplyResults(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		runtime applyRuntime
		kind    reconcile.ResultKind
		code    string
		scaled  int
	}{
		{name: "accepted", kind: reconcile.Applied, scaled: 1},
		{name: "rejected", runtime: applyRuntime{reply: replicagroup.Reply{Rejected: true, Code: "refused"}}, kind: reconcile.Retry, code: "refused"},
		{name: "error", runtime: applyRuntime{err: errors.New("token=secret")}, kind: reconcile.Retry, code: deployment.CodeGroupUnreached},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			id := entity.NewID[replicagroup.ReplicaGroupKind](uuid.UUID{1})
			store := &applyStore{plans: deployment.GroupApplies{Applies: []deployment.GroupApply{{
				Spec: replicagroup.ReplicaGroupSpec{Group: id}, Applied: deployment.AppliedGroup{Replicas: 2},
			}}}}
			m, err := replicagroupmachine.New(struct{ replicagroupmachine.Store }{})
			if err != nil {
				t.Fatal(err)
			}
			if err := m.RunEnvironments(store, &tc.runtime, replicagroupmachine.Options{}); err != nil {
				t.Fatal(err)
			}
			results := 0
			for _, a := range m.Actions() {
				if a.Phase() != deployment.PhaseApply || a.State() != deployment.GroupDeploying {
					continue
				}
				got, err := a.Apply(t.Context(), []replicagroupmachine.Row{{ID: id.Runtime()}})
				if err != nil {
					t.Fatal(err)
				}
				results++
				if got[0].Kind != tc.kind {
					t.Errorf("result = %v, want %v", got[0].Kind, tc.kind)
				}
			}
			if results != 1 || len(store.recorded) != 1 {
				t.Fatalf("applies = %d, records = %d", results, len(store.recorded))
			}
			if got := store.recorded[0]; got.Code != tc.code || got.Message == "token=secret" {
				t.Errorf("record = %q %q, want code %q", got.Code, got.Message, tc.code)
			}
			if len(tc.runtime.scaled) != tc.scaled {
				t.Errorf("scaled %v, want %d calls", tc.runtime.scaled, tc.scaled)
			}
		})
	}
}
