package projectmachine_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/project"
	"github.com/lablup/backend.ai/internal/reconcile"
	projectmachine "github.com/lablup/backend.ai/internal/worker/machines/project"
)

func newID() entity.ProjectID { return entity.NewID[entity.ProjectKind](uuid.Must(uuid.NewV7())) }

// fakeStore returns the facts it is given and keeps the arguments.
type fakeStore struct {
	candidates []entity.ProjectID
	moved      []entity.ProjectID
	purge      project.PurgeResult
	err        error

	children []entity.ProjectID
	deleted  []entity.ProjectID
	ended    []entity.ProjectID
	limit    int

	applied []entity.ProjectID
	called  string
}

func (f *fakeStore) Current(context.Context, []entity.ProjectID) ([]projectmachine.Row, error) {
	return nil, f.err
}

func (f *fakeStore) BeginPurgeCandidates(context.Context, time.Duration, time.Duration, int) ([]entity.ProjectID, error) {
	f.called = "begin_purge"
	return f.candidates, f.err
}

func (f *fakeStore) BeginPurgeOwnedCandidates(context.Context, time.Duration, time.Duration, int) ([]entity.ProjectID, error) {
	f.called = "begin_purge_owned"
	return f.candidates, f.err
}

func (f *fakeStore) PurgeCandidates(context.Context, time.Duration, time.Duration, int) ([]entity.ProjectID, error) {
	f.called = "purge"
	return f.candidates, f.err
}

func (f *fakeStore) BeginPurge(_ context.Context, ids []entity.ProjectID) ([]entity.ProjectID, error) {
	f.applied, f.called = ids, "begin_purge"
	return f.moved, f.err
}

func (f *fakeStore) BeginPurgeOwned(_ context.Context, ids []entity.ProjectID) ([]entity.ProjectID, error) {
	f.applied, f.called = ids, "begin_purge_owned"
	return f.moved, f.err
}

func (f *fakeStore) Purge(_ context.Context, ids []entity.ProjectID) (project.PurgeResult, error) {
	f.applied = ids
	return f.purge, f.err
}

func (f *fakeStore) RequestChildrenCandidates(_ context.Context, _, _ time.Duration, limit int) ([]entity.ProjectID, error) {
	f.called, f.limit = "request_children", limit
	return f.candidates, f.err
}

func (f *fakeStore) RequestChildren(_ context.Context, ids []entity.ProjectID) ([]entity.ProjectID, error) {
	f.applied, f.called = ids, "request_children"
	return f.children, f.err
}

func (f *fakeStore) DeleteDeploymentsCandidates(_ context.Context, _, _ time.Duration, limit int) ([]entity.ProjectID, error) {
	f.called, f.limit = "delete_deployments", limit
	return f.candidates, f.err
}

func (f *fakeStore) DeleteDeployments(_ context.Context, ids []entity.ProjectID) ([]entity.ProjectID, error) {
	f.applied, f.called = ids, "delete_deployments"
	return f.deleted, f.err
}

func (f *fakeStore) DeleteSessionsCandidates(_ context.Context, _, _ time.Duration, limit int) ([]entity.ProjectID, error) {
	f.called, f.limit = "delete_sessions", limit
	return f.candidates, f.err
}

func (f *fakeStore) DeleteSessions(_ context.Context, ids []entity.ProjectID) ([]entity.ProjectID, error) {
	f.applied, f.called = ids, "delete_sessions"
	return f.ended, f.err
}

func childrenAction(t *testing.T, s *fakeStore) reconcile.Action[lifecycle.State, lifecycle.DesiredState] {
	t.Helper()
	return action(t, s, "request_children")
}

func action(t *testing.T, s *fakeStore, phase string) reconcile.Action[lifecycle.State, lifecycle.DesiredState] {
	t.Helper()
	m, err := projectmachine.New(s)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	for _, a := range m.Actions() {
		if a.Phase() == phase && a.State() == lifecycle.StatePurging {
			return a
		}
	}
	t.Fatalf("no action %s of purging", phase)
	return nil
}

func stepFrom(t *testing.T, s *fakeStore, phase string, from lifecycle.State) reconcile.Step[lifecycle.State, lifecycle.DesiredState] {
	t.Helper()
	m, err := projectmachine.New(s)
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

func rows(state lifecycle.State, ids ...entity.ProjectID) []projectmachine.Row {
	out := make([]projectmachine.Row, 0, len(ids))
	for _, id := range ids {
		out = append(out, projectmachine.Row{ID: id.Runtime(), State: state, Desired: lifecycle.DesiredPurged})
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

func TestMachineHasAStepForEachTransitionOfTheOwnedLifecycle(t *testing.T) {
	m, err := projectmachine.New(&fakeStore{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if m.Type() != "project" {
		t.Fatalf("Type = %s, want project", m.Type())
	}
	var got, want []string
	for _, s := range m.Steps() {
		got = append(got, s.Transition().Phase+"/"+string(s.Transition().From))
	}
	for _, tr := range lifecycle.OwnedTransitions() {
		want = append(want, tr.Phase+"/"+string(tr.From))
	}
	if !slices.Equal(got, want) {
		t.Fatalf("steps = %v, want %v", got, want)
	}
}

func TestNewRejectsANilStore(t *testing.T) {
	if _, err := projectmachine.New(nil); err == nil {
		t.Fatal("New(nil) = nil error")
	}
}

func TestBeginPurgeStepsUseTheirOwnCandidates(t *testing.T) {
	for _, c := range []struct {
		from lifecycle.State
		want string
	}{{lifecycle.StateDeleted, "begin_purge"}, {lifecycle.StateReady, "begin_purge_owned"}} {
		s := &fakeStore{candidates: []entity.ProjectID{newID()}}
		got, err := stepFrom(t, s, "begin_purge", c.from).Candidates(context.Background(), reconcile.Backoff{}, 10)
		if err != nil || len(got) != 1 || s.called != c.want {
			t.Fatalf("from %s: candidates %v, error %v, store called %q, want %q", c.from, got, err, s.called, c.want)
		}
	}
}

func TestBeginPurgeIsDoneForAMovedRowAndStaleForTheOthers(t *testing.T) {
	for _, from := range []lifecycle.State{lifecycle.StateDeleted, lifecycle.StateReady} {
		a, b := newID(), newID()
		s := &fakeStore{moved: []entity.ProjectID{a}}
		got, err := stepFrom(t, s, "begin_purge", from).Apply(context.Background(), rows(from, a, b))
		if err != nil {
			t.Fatalf("Apply: %v", err)
		}
		if want := []reconcile.ResultKind{reconcile.Done, reconcile.Stale}; !slices.Equal(kinds(got), want) {
			t.Fatalf("from %s: results = %v, want %v", from, kinds(got), want)
		}
	}
}

func TestPurgeIsDoneWaitOrStale(t *testing.T) {
	a, b, c := newID(), newID(), newID()
	s := &fakeStore{purge: project.PurgeResult{Purged: []entity.ProjectID{a}, WithChildren: []entity.ProjectID{b}}}
	got, err := stepFrom(t, s, "purge", lifecycle.StatePurging).Apply(context.Background(), rows(lifecycle.StatePurging, a, b, c))
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if want := []reconcile.ResultKind{reconcile.Done, reconcile.Wait, reconcile.Stale}; !slices.Equal(kinds(got), want) {
		t.Fatalf("results = %v, want %v", kinds(got), want)
	}
}

func TestAStoreErrorIsReturned(t *testing.T) {
	boom := errors.New("boom")
	s := &fakeStore{err: boom}
	if _, err := stepFrom(t, s, "purge", lifecycle.StatePurging).Apply(context.Background(), rows(lifecycle.StatePurging, newID())); !errors.Is(err, boom) {
		t.Fatalf("error = %v, want %v", err, boom)
	}
}

func TestRequestChildrenLeavesOutTheSkippedProjects(t *testing.T) {
	a, b, c := newID(), newID(), newID()
	s := &fakeStore{candidates: []entity.ProjectID{a, b, c}}
	got, err := childrenAction(t, s).Candidates(context.Background(), reconcile.Backoff{}, []entity.RuntimeID{a.Runtime()}, 1)
	if err != nil {
		t.Fatalf("Candidates: %v", err)
	}
	if want := []entity.RuntimeID{b.Runtime()}; !slices.Equal(got, want) || s.limit != 2 {
		t.Fatalf("candidates = %v, limit asked %d, want %v and 2", got, s.limit, want)
	}
}

func TestRequestChildrenIsAppliedForAChangedProjectAndStaleForTheOthers(t *testing.T) {
	a, b := newID(), newID()
	s := &fakeStore{children: []entity.ProjectID{a}}
	got, err := childrenAction(t, s).Apply(context.Background(), rows(lifecycle.StatePurging, a, b))
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if want := []reconcile.ResultKind{reconcile.Applied, reconcile.Stale}; !slices.Equal(kinds(got), want) {
		t.Fatalf("results = %v, want %v", kinds(got), want)
	}
}

func TestDeleteDeploymentsLeavesOutTheSkippedProjects(t *testing.T) {
	a, b, c := newID(), newID(), newID()
	s := &fakeStore{candidates: []entity.ProjectID{a, b, c}}
	got, err := action(t, s, "delete_deployments").Candidates(context.Background(), reconcile.Backoff{}, []entity.RuntimeID{a.Runtime()}, 1)
	if err != nil {
		t.Fatalf("Candidates: %v", err)
	}
	if want := []entity.RuntimeID{b.Runtime()}; !slices.Equal(got, want) || s.limit != 2 || s.called != "delete_deployments" {
		t.Fatalf("candidates = %v, limit asked %d, want %v and 2", got, s.limit, want)
	}
}

func TestDeleteDeploymentsIsAppliedForAChangedProjectAndStaleForTheOthers(t *testing.T) {
	a, b := newID(), newID()
	s := &fakeStore{deleted: []entity.ProjectID{a}}
	got, err := action(t, s, "delete_deployments").Apply(context.Background(), rows(lifecycle.StatePurging, a, b))
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if want := []reconcile.ResultKind{reconcile.Applied, reconcile.Stale}; !slices.Equal(kinds(got), want) {
		t.Fatalf("results = %v, want %v", kinds(got), want)
	}
}

func TestDeleteSessionsLeavesOutTheSkippedProjects(t *testing.T) {
	a, b, c := newID(), newID(), newID()
	s := &fakeStore{candidates: []entity.ProjectID{a, b, c}}
	got, err := action(t, s, "delete_sessions").Candidates(context.Background(), reconcile.Backoff{}, []entity.RuntimeID{a.Runtime()}, 1)
	if err != nil {
		t.Fatalf("Candidates: %v", err)
	}
	if want := []entity.RuntimeID{b.Runtime()}; !slices.Equal(got, want) || s.limit != 2 || s.called != "delete_sessions" {
		t.Fatalf("candidates = %v, limit asked %d, want %v and 2", got, s.limit, want)
	}
}

func TestDeleteSessionsIsAppliedForAChangedProjectAndStaleForTheOthers(t *testing.T) {
	a, b := newID(), newID()
	s := &fakeStore{ended: []entity.ProjectID{a}}
	got, err := action(t, s, "delete_sessions").Apply(context.Background(), rows(lifecycle.StatePurging, a, b))
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if want := []reconcile.ResultKind{reconcile.Applied, reconcile.Stale}; !slices.Equal(kinds(got), want) {
		t.Fatalf("results = %v, want %v", kinds(got), want)
	}
}

func TestDeleteSessionsReturnsTheErrorOfTheStore(t *testing.T) {
	want := errors.New("refused")
	s := &fakeStore{err: want}
	if _, err := action(t, s, "delete_sessions").Apply(context.Background(), rows(lifecycle.StatePurging, newID())); !errors.Is(err, want) {
		t.Fatalf("err = %v, want %v", err, want)
	}
}
