package replicagroupmachine_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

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
	applied  []deployment.ReplicaGroupID
}

func (s *applyStore) PlanApplies(context.Context, deployment.GroupState, []deployment.ReplicaGroupID, []entity.ExecutionEnvironmentID) (deployment.GroupApplies, error) {
	return s.plans, nil
}

func (s *applyStore) Withdrawable(context.Context, deployment.GroupApply) (bool, error) {
	return true, nil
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
	reply   replicagroup.Reply
	err     error
	scaled  []int32
	deleted int
	// deleteErr is what Delete returns.
	deleteErr error
}

func (r *applyRuntime) Delete(context.Context, entity.ExecutionEnvironmentID, replicagroup.ReplicaGroupID) error {
	r.deleted++
	return r.deleteErr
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
		held    bool
	}{
		{name: "accepted", kind: reconcile.Applied, scaled: 1},
		// The content is not applied: the apply of the runtime would reject it.
		{name: "number alone", held: true, runtime: applyRuntime{reply: replicagroup.Reply{Rejected: true, Code: "refused"}},
			kind: reconcile.Applied, scaled: 1},
		{name: "rejected", runtime: applyRuntime{reply: replicagroup.Reply{Rejected: true, Code: "refused"}}, kind: reconcile.Retry, code: "refused"},
		{name: "error", runtime: applyRuntime{err: errors.New("token=secret")}, kind: reconcile.Retry, code: deployment.CodeGroupUnreached},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			id := entity.NewID[replicagroup.ReplicaGroupKind](uuid.UUID{1})
			store := &applyStore{plans: deployment.GroupApplies{Applies: []deployment.GroupApply{{
				Spec: replicagroup.ReplicaGroupSpec{Group: id}, Applied: deployment.AppliedGroup{Replicas: 2}, Held: tc.held, NumberOnly: tc.held,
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

// batchStore fails the plan of one group and refuses another.
type batchStore struct {
	applyStore
	broken, refused deployment.ReplicaGroupID
}

func (s *batchStore) PlanApplies(_ context.Context, _ deployment.GroupState, ids []deployment.ReplicaGroupID, _ []entity.ExecutionEnvironmentID) (deployment.GroupApplies, error) {
	switch ids[0] {
	case s.broken:
		return deployment.GroupApplies{}, errors.New("the database failed")
	case s.refused:
		return deployment.GroupApplies{Refused: ids}, nil
	}
	return deployment.GroupApplies{Applies: []deployment.GroupApply{{Spec: replicagroup.ReplicaGroupSpec{Group: ids[0]}}}}, nil
}

func (s *batchStore) RecordApplies(ctx context.Context, from deployment.GroupState, results []deployment.GroupApplyResult) ([]deployment.ReplicaGroupID, error) {
	s.applied = append(s.applied, results[0].Apply.Spec.Group)
	return s.applyStore.RecordApplies(ctx, from, results)
}

func TestAFailureOfOneGroupDoesNotStopTheBatch(t *testing.T) {
	t.Parallel()
	id := func(n byte) deployment.ReplicaGroupID {
		return entity.NewID[replicagroup.ReplicaGroupKind](uuid.UUID{n})
	}
	broken, refused, good := id(1), id(2), id(3)
	store := &batchStore{broken: broken, refused: refused}
	m, err := replicagroupmachine.New(struct{ replicagroupmachine.Store }{})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.RunEnvironments(store, &applyRuntime{}, replicagroupmachine.Options{}); err != nil {
		t.Fatal(err)
	}
	for _, a := range m.Actions() {
		if a.Phase() != deployment.PhaseApply || a.State() != deployment.GroupDeploying {
			continue
		}
		rows := []replicagroupmachine.Row{{ID: broken.Runtime()}, {ID: refused.Runtime()}, {ID: good.Runtime()}}
		if _, err := a.Apply(t.Context(), rows); err == nil {
			t.Error("the error of the broken group is lost")
		}
		if !slices.Equal(store.applied, []deployment.ReplicaGroupID{good}) {
			t.Errorf("applied = %v, want %v", store.applied, good)
		}
		got, err := a.Apply(t.Context(), rows[1:])
		if err != nil {
			t.Fatal(err)
		}
		if got[0].Kind != reconcile.Retry || got[1].Kind != reconcile.Applied {
			t.Errorf("results = %v, %v, want retry and applied", got[0].Kind, got[1].Kind)
		}
	}
}

// envStore plans each group in the environment of its first byte.
type envStore struct{ applyStore }

func (s *envStore) PlanApplies(_ context.Context, _ deployment.GroupState, ids []deployment.ReplicaGroupID, leftOut []entity.ExecutionEnvironmentID) (deployment.GroupApplies, error) {
	env := entity.NewID[entity.ExecutionEnvironmentKind](uuid.UUID{ids[0].UUID()[0]})
	if slices.Contains(leftOut, env) {
		return deployment.GroupApplies{Held: ids}, nil
	}
	return deployment.GroupApplies{Applies: []deployment.GroupApply{{EnvironmentID: env, Spec: replicagroup.ReplicaGroupSpec{Group: ids[0]}}}}, nil
}

func (s *envStore) RecordApplies(ctx context.Context, from deployment.GroupState, results []deployment.GroupApplyResult) ([]deployment.ReplicaGroupID, error) {
	s.applied = append(s.applied, results[0].Apply.Spec.Group)
	return s.applyStore.RecordApplies(ctx, from, results)
}

// silentRuntime does not answer for one environment.
type silentRuntime struct {
	applyRuntime
	silent entity.ExecutionEnvironmentID
	called []deployment.ReplicaGroupID
}

func (r *silentRuntime) Apply(ctx context.Context, env entity.ExecutionEnvironmentID, spec replicagroup.ReplicaGroupSpec) (replicagroup.Reply, error) {
	r.called = append(r.called, spec.Group)
	if env == r.silent {
		<-ctx.Done()
		return replicagroup.Reply{}, ctx.Err()
	}
	return replicagroup.Reply{}, nil
}

func TestASilentEnvironmentIsCalledOnceInABatch(t *testing.T) {
	t.Parallel()
	id := func(env, n byte) deployment.ReplicaGroupID {
		return entity.NewID[replicagroup.ReplicaGroupKind](uuid.UUID{env, n})
	}
	first, second, other := id(1, 1), id(1, 2), id(2, 3)
	store := &envStore{}
	runtime := &silentRuntime{silent: entity.NewID[entity.ExecutionEnvironmentKind](uuid.UUID{1})}
	m, err := replicagroupmachine.New(struct{ replicagroupmachine.Store }{})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.RunEnvironments(store, runtime, replicagroupmachine.Options{CallTimeout: time.Nanosecond}); err != nil {
		t.Fatal(err)
	}
	for _, a := range m.Actions() {
		if a.Phase() != deployment.PhaseApply || a.State() != deployment.GroupDeploying {
			continue
		}
		got, err := a.Apply(t.Context(), []replicagroupmachine.Row{{ID: first.Runtime()}, {ID: second.Runtime()}, {ID: other.Runtime()}})
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(runtime.called, []deployment.ReplicaGroupID{first, other}) {
			t.Errorf("called = %v, want %v and %v", runtime.called, first, other)
		}
		if got[0].Kind != reconcile.Retry || got[1].Kind != reconcile.Wait {
			t.Errorf("results = %v, %v, want retry and wait", got[0].Kind, got[1].Kind)
		}
		if !slices.Equal(store.applied, runtime.called) {
			t.Errorf("recorded %v, want %v", store.applied, runtime.called)
		}
	}
}

func TestARejectedGroupOfSessionsIsWithdrawn(t *testing.T) {
	t.Parallel()
	rejected := replicagroup.Reply{Rejected: true, Code: "refused"}
	cases := map[string]struct {
		runtime      applyRuntime
		withdrawable bool
		deleted      int
		withdrawn    bool
	}{
		"rejected":         {runtime: applyRuntime{reply: rejected}, withdrawable: true, deleted: 1, withdrawn: true},
		"not withdrawable": {runtime: applyRuntime{reply: rejected}},
		"delete failed":    {runtime: applyRuntime{reply: rejected, deleteErr: errors.New("down")}, withdrawable: true, deleted: 1},
		"unknown answer":   {runtime: applyRuntime{err: errors.New("down")}, withdrawable: true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			id := entity.NewID[replicagroup.ReplicaGroupKind](uuid.UUID{1})
			store := &applyStore{plans: deployment.GroupApplies{Applies: []deployment.GroupApply{{
				Spec: replicagroup.ReplicaGroupSpec{Group: id}, Withdrawable: tc.withdrawable,
			}}}}
			m, err := replicagroupmachine.New(struct{ replicagroupmachine.Store }{})
			if err != nil {
				t.Fatal(err)
			}
			if err := m.RunEnvironments(store, &tc.runtime, replicagroupmachine.Options{}); err != nil {
				t.Fatal(err)
			}
			for _, a := range m.Actions() {
				if a.Phase() != deployment.PhaseApply || a.State() != deployment.GroupReady {
					continue
				}
				if _, err := a.Apply(t.Context(), []replicagroupmachine.Row{{ID: id.Runtime()}}); err != nil {
					t.Fatal(err)
				}
			}
			if len(store.recorded) != 1 || store.recorded[0].Withdrawn != tc.withdrawn || tc.runtime.deleted != tc.deleted {
				t.Errorf("records = %+v, deletions = %d", store.recorded, tc.runtime.deleted)
			}
		})
	}
}
