package replicamachine_test

import (
	"context"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/reconcile"
	replicamachine "github.com/lablup/backend.ai/internal/worker/machines/replica"
)

func newID() deployment.ReplicaID {
	return entity.NewID[deployment.ReplicaKind](uuid.Must(uuid.NewV7()))
}

// fakeStore returns the facts it is given. The methods it does not define panic through the
// nil Store.
type fakeStore struct {
	replicamachine.Store
	moved []deployment.ReplicaID
	asked []deployment.ReplicaID
	step  deployment.ReplicaStep
}

func (f *fakeStore) MoveReplicas(_ context.Context, step deployment.ReplicaStep, _ []deployment.ReplicaID) ([]deployment.ReplicaID, error) {
	f.step = step
	return f.moved, nil
}

func (f *fakeStore) TerminateSessions(context.Context, []deployment.ReplicaID) ([]deployment.ReplicaID, error) {
	return f.asked, nil
}

func rows(state deployment.ReplicaState, ids ...deployment.ReplicaID) []replicamachine.Row {
	out := make([]replicamachine.Row, 0, len(ids))
	for _, id := range ids {
		out = append(out, replicamachine.Row{ID: id.Runtime(), State: state, Desired: lifecycle.NoRequest})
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
	if _, err := replicamachine.New(nil, nil, nil); err == nil {
		t.Fatal("New(nil) = nil error")
	}
}

func TestACreatingReplicaRunsBeforeItFailsOrEnds(t *testing.T) {
	m, err := replicamachine.New(&fakeStore{}, nil, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if m.Type() != "replica" {
		t.Fatalf("Type = %s, want replica", m.Type())
	}
	var phases []string
	for _, s := range m.Steps() {
		if tr := s.Transition(); tr.From == deployment.ReplicaCreating {
			phases = append(phases, tr.Phase)
		}
	}
	want := []string{deployment.PhaseBeginRunning, deployment.PhaseFailCreating, deployment.PhaseBeginTerminating}
	if !slices.Equal(phases, want) {
		t.Fatalf("steps from creating = %v, want %v", phases, want)
	}
}

func TestAMoveIsDoneForAMovedReplicaAndStaleForTheOthers(t *testing.T) {
	a, b := newID(), newID()
	s := &fakeStore{moved: []deployment.ReplicaID{a}}
	m, err := replicamachine.New(s, nil, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	got, err := m.Steps()[0].Apply(context.Background(), rows(deployment.ReplicaCreating, a, b))
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if want := []reconcile.ResultKind{reconcile.Done, reconcile.Stale}; !slices.Equal(kinds(got), want) {
		t.Fatalf("results = %v, want %v", kinds(got), want)
	}
	if s.step.Phase != deployment.PhaseBeginRunning || s.step.To != deployment.ReplicaRunning {
		t.Fatalf("store step = %+v", s.step)
	}
}

func TestTheSessionEndIsDoneForAReplicaThatWasAsked(t *testing.T) {
	a, b := newID(), newID()
	m, err := replicamachine.New(&fakeStore{asked: []deployment.ReplicaID{a}}, nil, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	got, err := m.Actions()[0].Apply(context.Background(), rows(deployment.ReplicaTerminating, a, b))
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if want := []reconcile.ResultKind{reconcile.Done, reconcile.Stale}; !slices.Equal(kinds(got), want) {
		t.Fatalf("results = %v, want %v", kinds(got), want)
	}
}
