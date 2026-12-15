package usermachine_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/user"
	"github.com/lablup/backend.ai/internal/reconcile"
	usermachine "github.com/lablup/backend.ai/internal/worker/machines/user"
)

func newID() entity.UserID { return entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())) }

// fakeStore returns the facts it is given and keeps the arguments.
type fakeStore struct {
	candidates []entity.UserID
	moved      []entity.UserID
	purge      user.PurgeResult
	err        error

	applied []entity.UserID
	called  string
}

func (f *fakeStore) Current(context.Context, []entity.UserID) ([]usermachine.Row, error) {
	return nil, f.err
}

func (f *fakeStore) BeginPurgeCandidates(context.Context, time.Duration, time.Duration, int) ([]entity.UserID, error) {
	f.called = "begin_purge"
	return f.candidates, f.err
}

func (f *fakeStore) BeginPurgeOwnedCandidates(context.Context, time.Duration, time.Duration, int) ([]entity.UserID, error) {
	f.called = "begin_purge_owned"
	return f.candidates, f.err
}

func (f *fakeStore) PurgeCandidates(context.Context, time.Duration, time.Duration, int) ([]entity.UserID, error) {
	f.called = "purge"
	return f.candidates, f.err
}

func (f *fakeStore) BeginPurge(_ context.Context, ids []entity.UserID) ([]entity.UserID, error) {
	f.applied, f.called = ids, "begin_purge"
	return f.moved, f.err
}

func (f *fakeStore) BeginPurgeOwned(_ context.Context, ids []entity.UserID) ([]entity.UserID, error) {
	f.applied, f.called = ids, "begin_purge_owned"
	return f.moved, f.err
}

func (f *fakeStore) Purge(_ context.Context, ids []entity.UserID) (user.PurgeResult, error) {
	f.applied = ids
	return f.purge, f.err
}

func (f *fakeStore) RequestChildrenCandidates(context.Context, time.Duration, time.Duration, int) ([]entity.UserID, error) {
	return f.candidates, f.err
}

func (f *fakeStore) RequestChildren(_ context.Context, ids []entity.UserID) ([]entity.UserID, error) {
	f.applied = ids
	return f.moved, f.err
}

func TestRequestChildrenIsAppliedForAUserWhoseProjectChanged(t *testing.T) {
	a, b := newID(), newID()
	s := &fakeStore{moved: []entity.UserID{a}}
	m, err := usermachine.New(s)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	actions := m.Actions()
	if len(actions) != 1 || actions[0].Phase() != "request_children" || actions[0].State() != lifecycle.StatePurging {
		t.Fatalf("actions = %v", actions)
	}
	got, err := actions[0].Apply(context.Background(), rows(lifecycle.StatePurging, a, b))
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if want := []reconcile.ResultKind{reconcile.Applied, reconcile.Stale}; !slices.Equal(kinds(got), want) {
		t.Fatalf("results = %v, want %v", kinds(got), want)
	}
}

func stepFrom(t *testing.T, s *fakeStore, phase string, from lifecycle.State) reconcile.Step[lifecycle.State, lifecycle.DesiredState] {
	t.Helper()
	m, err := usermachine.New(s)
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

func rows(state lifecycle.State, ids ...entity.UserID) []usermachine.Row {
	out := make([]usermachine.Row, 0, len(ids))
	for _, id := range ids {
		out = append(out, usermachine.Row{ID: id.Runtime(), State: state, Desired: lifecycle.DesiredPurged})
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
	m, err := usermachine.New(&fakeStore{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if m.Type() != "user" {
		t.Fatalf("Type = %s, want user", m.Type())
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
	if _, err := usermachine.New(nil); err == nil {
		t.Fatal("New(nil) = nil error")
	}
}

func TestBeginPurgeStepsUseTheirOwnCandidates(t *testing.T) {
	for _, c := range []struct {
		from lifecycle.State
		want string
	}{{lifecycle.StateDeleted, "begin_purge"}, {lifecycle.StateReady, "begin_purge_owned"}} {
		s := &fakeStore{candidates: []entity.UserID{newID()}}
		got, err := stepFrom(t, s, "begin_purge", c.from).Candidates(context.Background(), reconcile.Backoff{}, 10)
		if err != nil || len(got) != 1 || s.called != c.want {
			t.Fatalf("from %s: candidates %v, error %v, store called %q, want %q", c.from, got, err, s.called, c.want)
		}
	}
}

func TestBeginPurgeIsDoneForAMovedRowAndStaleForTheOthers(t *testing.T) {
	for _, from := range []lifecycle.State{lifecycle.StateDeleted, lifecycle.StateReady} {
		a, b := newID(), newID()
		s := &fakeStore{moved: []entity.UserID{a}}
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
	s := &fakeStore{purge: user.PurgeResult{Purged: []entity.UserID{a}, WithChildren: []entity.UserID{b}}}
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
