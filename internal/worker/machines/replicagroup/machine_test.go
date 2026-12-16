package replicagroupmachine_test

import (
	"context"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/reconcile"
	replicagroupmachine "github.com/lablup/backend.ai/internal/worker/machines/replicagroup"
)

func newID() deployment.ReplicaGroupID {
	return entity.NewID[deployment.ReplicaGroupKind](uuid.Must(uuid.NewV7()))
}

// fakeStore returns the facts it is given. The methods it does not define panic through the
// nil Store.
type fakeStore struct {
	replicagroupmachine.Store
	moved  []deployment.ReplicaGroupID
	scaled deployment.Scaled
	step   deployment.GroupStep
}

func (f *fakeStore) MoveGroups(_ context.Context, step deployment.GroupStep, _ []deployment.ReplicaGroupID) ([]deployment.ReplicaGroupID, error) {
	f.step = step
	return f.moved, nil
}

func (f *fakeStore) ScaleGroups(context.Context, deployment.GroupState, []deployment.ReplicaGroupID) (deployment.Scaled, error) {
	return f.scaled, nil
}

func rows(state deployment.GroupState, ids ...deployment.ReplicaGroupID) []replicagroupmachine.Row {
	out := make([]replicagroupmachine.Row, 0, len(ids))
	for _, id := range ids {
		out = append(out, replicagroupmachine.Row{ID: id.Runtime(), State: state, Desired: lifecycle.NoRequest})
	}
	return out
}

func kinds(rs []reconcile.Result) []reconcile.ResultKind {
	out := make([]reconcile.ResultKind, 0, len(rs))
	for _, r := range rs {
		out = append(out, r.Kind)
	}
	return out
}

func TestNewRejectsANilStore(t *testing.T) {
	if _, err := replicagroupmachine.New(nil); err == nil {
		t.Fatal("New(nil) = nil error")
	}
}

func TestADeployingGroupChecksTheTerminationBeforeTheFinishes(t *testing.T) {
	m, err := replicagroupmachine.New(&fakeStore{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if m.Type() != "replica_group" {
		t.Fatalf("Type = %s, want replica_group", m.Type())
	}
	var phases []string
	for _, s := range m.Steps() {
		if tr := s.Transition(); tr.From == deployment.GroupDeploying {
			phases = append(phases, tr.Phase)
		}
	}
	want := []string{deployment.PhaseBeginTerminating, deployment.PhaseFinishRollingBack, deployment.PhaseFinishDeploying}
	if !slices.Equal(phases, want) {
		t.Fatalf("steps from deploying = %v, want %v", phases, want)
	}
}

func TestAMoveIsDoneForAMovedGroupAndStaleForTheOthers(t *testing.T) {
	a, b := newID(), newID()
	s := &fakeStore{moved: []deployment.ReplicaGroupID{a}}
	m, err := replicagroupmachine.New(s)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	got, err := m.Steps()[0].Apply(context.Background(), rows(deployment.GroupReady, a, b))
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if want := []reconcile.ResultKind{reconcile.Done, reconcile.Stale}; !slices.Equal(kinds(got), want) {
		t.Fatalf("results = %v, want %v", kinds(got), want)
	}
	if s.step.Phase != m.Steps()[0].Transition().Phase {
		t.Fatalf("store step = %+v", s.step)
	}
}

func TestScaleRetriesAGroupWhoseSessionCreationWasRefused(t *testing.T) {
	changed, refused, gone := newID(), newID(), newID()
	s := &fakeStore{scaled: deployment.Scaled{Changed: []deployment.ReplicaGroupID{changed}, Rejected: []deployment.ReplicaGroupID{refused}}}
	m, err := replicagroupmachine.New(s)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	var scale reconcile.Action[deployment.GroupState, lifecycle.DesiredState]
	for _, a := range m.Actions() {
		if a.Phase() == deployment.PhaseScale && a.State() == deployment.GroupReady {
			scale = a
		}
	}
	got, err := scale.Apply(context.Background(), rows(deployment.GroupReady, changed, refused, gone))
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if want := []reconcile.ResultKind{reconcile.Applied, reconcile.Retry, reconcile.Stale}; !slices.Equal(kinds(got), want) {
		t.Fatalf("results = %v, want %v", kinds(got), want)
	}
}
