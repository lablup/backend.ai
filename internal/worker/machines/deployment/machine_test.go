package deploymentmachine_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/reconcile"
	deploymentmachine "github.com/lablup/backend.ai/internal/worker/machines/deployment"
)

func newID() entity.DeploymentID { return entity.NewID[entity.DeploymentKind](uuid.Must(uuid.NewV7())) }

// fakeStore returns the facts it is given and keeps the arguments. The methods it does not
// define panic through the nil Store.
type fakeStore struct {
	deploymentmachine.Store
	metrics, routes bool

	candidates []entity.DeploymentID
	moved      []entity.DeploymentID
	shifted    deployment.Shifted
	scaled     deployment.AutoScaled
	err        error

	step    deployment.Step
	applied []entity.DeploymentID
}

func (f *fakeStore) HasMetrics() bool { return f.metrics }

func (f *fakeStore) HasRoutes() bool { return f.routes }

func (f *fakeStore) DeploymentCandidates(_ context.Context, step deployment.Step, _ deployment.Backoff, _ int) ([]entity.DeploymentID, error) {
	f.step = step
	return f.candidates, f.err
}

func (f *fakeStore) MoveDeployments(_ context.Context, step deployment.Step, ids []entity.DeploymentID) ([]entity.DeploymentID, error) {
	f.step, f.applied = step, ids
	return f.moved, f.err
}

func (f *fakeStore) ShiftTraffic(_ context.Context, ids []entity.DeploymentID) (deployment.Shifted, error) {
	f.applied = ids
	return f.shifted, f.err
}

func (f *fakeStore) AutoScale(_ context.Context, _ deployment.State, ids []entity.DeploymentID) (deployment.AutoScaled, error) {
	f.applied = ids
	return f.scaled, f.err
}

func rows(state deployment.State, desired deployment.DesiredState, ids ...entity.DeploymentID) []deploymentmachine.Row {
	out := make([]deploymentmachine.Row, 0, len(ids))
	for _, id := range ids {
		out = append(out, deploymentmachine.Row{ID: id.Runtime(), State: state, Desired: desired})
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

func stepOf(t *testing.T, s *fakeStore, phase string, from deployment.State) reconcile.Step[deployment.State, deployment.DesiredState] {
	t.Helper()
	m, err := deploymentmachine.New(s)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	for _, st := range m.Steps() {
		if tr := st.Transition(); tr.Phase == phase && tr.From == from {
			return st
		}
	}
	t.Fatalf("no step %s from %s", phase, from)
	return nil
}

func TestNewRejectsANilStore(t *testing.T) {
	if _, err := deploymentmachine.New(nil); err == nil {
		t.Fatal("New(nil) = nil error")
	}
}

func TestEachDesiredPairListsTheForceFirst(t *testing.T) {
	m, err := deploymentmachine.New(&fakeStore{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if m.Type() != "deployment" {
		t.Fatalf("Type = %s, want deployment", m.Type())
	}
	type pair struct {
		from    deployment.State
		desired deployment.DesiredState
	}
	first := map[pair]string{}
	for _, s := range m.Steps() {
		tr := s.Transition()
		k := pair{tr.From, tr.Desired}
		if _, ok := first[k]; !ok {
			first[k] = tr.Phase
		}
	}
	for k, phase := range first {
		hasForce := slices.ContainsFunc(m.Steps(), func(s reconcile.Step[deployment.State, deployment.DesiredState]) bool {
			tr := s.Transition()
			return tr.From == k.from && tr.Desired == k.desired && tr.Phase == deployment.PhaseForce
		})
		if hasForce && phase != deployment.PhaseForce {
			t.Fatalf("(%s, %s) starts with %s, want force first", k.from, k.desired, phase)
		}
	}
}

func TestActionsOfTheAutoScaleAndTheRouteNeedTheirCollaborators(t *testing.T) {
	phases := func(s *fakeStore) []string {
		m, err := deploymentmachine.New(s)
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		var out []string
		for _, a := range m.Actions() {
			out = append(out, a.Phase())
		}
		return out
	}
	bare := phases(&fakeStore{})
	for _, p := range []string{deployment.PhaseAutoScale, deployment.PhasePutRoute, deployment.PhaseDeleteRoute} {
		if slices.Contains(bare, p) {
			t.Fatalf("a store with no collaborator has the action %s", p)
		}
	}
	full := phases(&fakeStore{metrics: true, routes: true})
	for _, p := range []string{deployment.PhaseAutoScale, deployment.PhasePutRoute, deployment.PhaseDeleteRoute} {
		if !slices.Contains(full, p) {
			t.Fatalf("a store with the collaborators lacks the action %s", p)
		}
	}
}

func TestAStepAsksTheStoreForItsOwnPhase(t *testing.T) {
	s := &fakeStore{candidates: []entity.DeploymentID{newID()}}
	got, err := stepOf(t, s, deployment.PhaseBeginDeploying, deployment.StateReady).Candidates(context.Background(), reconcile.Backoff{}, 10)
	if err != nil || len(got) != 1 {
		t.Fatalf("candidates %v, error %v", got, err)
	}
	if s.step.Phase != deployment.PhaseBeginDeploying || s.step.From != deployment.StateReady || s.step.To != deployment.StateDeploying {
		t.Fatalf("step = %+v", s.step)
	}
}

func TestAMoveIsDoneForAMovedRowAndStaleForTheOthers(t *testing.T) {
	a, b := newID(), newID()
	s := &fakeStore{moved: []entity.DeploymentID{a}}
	got, err := stepOf(t, s, deployment.PhaseFinishDeploying, deployment.StateDeploying).
		Apply(context.Background(), rows(deployment.StateDeploying, deployment.DesiredReady, a, b))
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if want := []reconcile.ResultKind{reconcile.Done, reconcile.Stale}; !slices.Equal(kinds(got), want) {
		t.Fatalf("results = %v, want %v", kinds(got), want)
	}
}

func TestAMoveReturnsTheErrorOfTheStore(t *testing.T) {
	s := &fakeStore{err: errors.New("down")}
	_, err := stepOf(t, s, deployment.PhaseForce, deployment.StateReady).
		Apply(context.Background(), rows(deployment.StateReady, deployment.DesiredTerminated, newID()))
	if err == nil {
		t.Fatal("Apply returned no error")
	}
}

func TestTheTrafficActionWaitsWhenTheStrategyHasNothingToMove(t *testing.T) {
	moved, waiting, gone := newID(), newID(), newID()
	s := &fakeStore{shifted: deployment.Shifted{Moved: []entity.DeploymentID{moved}, Waiting: []entity.DeploymentID{waiting}}}
	m, err := deploymentmachine.New(s)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	var shift reconcile.Action[deployment.State, deployment.DesiredState]
	for _, a := range m.Actions() {
		if a.Phase() == deployment.PhaseShiftTraffic {
			shift = a
		}
	}
	got, err := shift.Apply(context.Background(), rows(deployment.StateDeploying, deployment.DesiredReady, moved, waiting, gone))
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if want := []reconcile.ResultKind{reconcile.Applied, reconcile.Wait, reconcile.Stale}; !slices.Equal(kinds(got), want) {
		t.Fatalf("results = %v, want %v", kinds(got), want)
	}
}

func TestACurrentRowOfAnotherTypeIsRefused(t *testing.T) {
	m, err := deploymentmachine.New(&fakeStore{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	other := entity.RuntimeID{Type: "project", UUID: uuid.Must(uuid.NewV7())}
	if _, err := m.Current(context.Background(), []entity.RuntimeID{other}); err == nil {
		t.Fatal("Current accepted an id of another type")
	}
}

func TestTheAutoScaleActionRetriesAFailedMetricAndAppliesAChangedCount(t *testing.T) {
	changed, failed, same := newID(), newID(), newID()
	s := &fakeStore{metrics: true, scaled: deployment.AutoScaled{Changed: []entity.DeploymentID{changed}, Failed: []entity.DeploymentID{failed}}}
	m, err := deploymentmachine.New(s)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	var scale reconcile.Action[deployment.State, deployment.DesiredState]
	for _, a := range m.Actions() {
		if a.Phase() == deployment.PhaseAutoScale && a.State() == deployment.StateReady {
			scale = a
		}
	}
	got, err := scale.Apply(context.Background(), rows(deployment.StateReady, deployment.DesiredReady, changed, failed, same))
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if want := []reconcile.ResultKind{reconcile.Applied, reconcile.Retry, reconcile.Done}; !slices.Equal(kinds(got), want) {
		t.Fatalf("results = %v, want %v", kinds(got), want)
	}
}
