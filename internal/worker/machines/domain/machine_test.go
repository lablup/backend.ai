package domainmachine_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/reconcile"
	domainmachine "github.com/lablup/backend.ai/internal/worker/machines/domain"
)

func newID() entity.DomainID { return entity.NewID[entity.DomainKind](uuid.Must(uuid.NewV7())) }

// fakeStore returns the facts it is given and keeps the arguments.
type fakeStore struct {
	candidates []entity.DomainID
	moved      []entity.DomainID
	purge      domain.PurgeResult
	err        error

	base, maximum time.Duration
	limit         int
	applied       []entity.DomainID
}

func (f *fakeStore) Current(context.Context, []entity.DomainID) ([]domainmachine.Row, error) {
	return nil, f.err
}

func (f *fakeStore) BeginPurgeCandidates(_ context.Context, base, maximum time.Duration, limit int) ([]entity.DomainID, error) {
	f.base, f.maximum, f.limit = base, maximum, limit
	return f.candidates, f.err
}

func (f *fakeStore) PurgeCandidates(_ context.Context, base, maximum time.Duration, limit int) ([]entity.DomainID, error) {
	f.base, f.maximum, f.limit = base, maximum, limit
	return f.candidates, f.err
}

func (f *fakeStore) BeginPurge(_ context.Context, ids []entity.DomainID) ([]entity.DomainID, error) {
	f.applied = ids
	return f.moved, f.err
}

func (f *fakeStore) Purge(_ context.Context, ids []entity.DomainID) (domain.PurgeResult, error) {
	f.applied = ids
	return f.purge, f.err
}

func (f *fakeStore) RequestChildrenCandidates(_ context.Context, base, maximum time.Duration, limit int) ([]entity.DomainID, error) {
	f.base, f.maximum, f.limit = base, maximum, limit
	return f.candidates, f.err
}

func (f *fakeStore) RequestChildren(_ context.Context, ids []entity.DomainID) ([]entity.DomainID, error) {
	f.applied = ids
	return f.moved, f.err
}

func TestRequestChildrenIsAppliedForADomainWhoseChildrenChanged(t *testing.T) {
	a, b := newID(), newID()
	s := &fakeStore{moved: []entity.DomainID{a}}
	m, err := domainmachine.New(s)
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

func stepOf(t *testing.T, s *fakeStore, phase string) reconcile.Step[lifecycle.State, lifecycle.DesiredState] {
	t.Helper()
	m, err := domainmachine.New(s)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	for _, st := range m.Steps() {
		if st.Transition().Phase == phase {
			return st
		}
	}
	t.Fatalf("no step %s", phase)
	return nil
}

func rows(state lifecycle.State, ids ...entity.DomainID) []domainmachine.Row {
	out := make([]domainmachine.Row, 0, len(ids))
	for _, id := range ids {
		out = append(out, domainmachine.Row{ID: id.Runtime(), State: state, Desired: lifecycle.DesiredPurged})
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

func TestMachineHasAStepForEachTransitionOfTheLifecycle(t *testing.T) {
	m, err := domainmachine.New(&fakeStore{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if m.Type() != "domain" {
		t.Fatalf("Type = %s, want domain", m.Type())
	}
	var got []string
	for _, s := range m.Steps() {
		got = append(got, s.Transition().Phase)
	}
	var want []string
	for _, tr := range lifecycle.Transitions() {
		want = append(want, tr.Phase)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("steps = %v, want %v", got, want)
	}
}

func TestNewRejectsANilStore(t *testing.T) {
	if _, err := domainmachine.New(nil); err == nil {
		t.Fatal("New(nil) = nil error, want an error")
	}
}

func TestCurrentRejectsAnIDOfAnotherType(t *testing.T) {
	m, err := domainmachine.New(&fakeStore{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	user := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())).Runtime()
	if _, err := m.Current(t.Context(), []entity.RuntimeID{user}); err == nil {
		t.Fatal("Current of a user id = nil error, want an error")
	}
}

func TestCandidatesPassTheBackoffAndTheLimit(t *testing.T) {
	for _, phase := range []string{"begin_purge", "purge"} {
		t.Run(phase, func(t *testing.T) {
			id := newID()
			s := &fakeStore{candidates: []entity.DomainID{id}}
			got, err := stepOf(t, s, phase).Candidates(t.Context(), reconcile.Backoff{Base: time.Second, Max: time.Minute}, 7)
			if err != nil {
				t.Fatalf("Candidates: %v", err)
			}
			if !slices.Equal(got, []entity.RuntimeID{id.Runtime()}) {
				t.Fatalf("candidates = %v, want %v", got, id)
			}
			if s.base != time.Second || s.maximum != time.Minute || s.limit != 7 {
				t.Fatalf("store got base %v max %v limit %d, want 1s 1m 7", s.base, s.maximum, s.limit)
			}
		})
	}
}

func TestBeginPurgeIsDoneForAMovedDomainAndStaleForTheOthers(t *testing.T) {
	moved, other := newID(), newID()
	s := &fakeStore{moved: []entity.DomainID{moved}}
	got, err := stepOf(t, s, "begin_purge").Apply(t.Context(), rows(lifecycle.StateDeleted, other, moved))
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if want := []reconcile.ResultKind{reconcile.Stale, reconcile.Done}; !slices.Equal(kinds(got), want) {
		t.Fatalf("results = %v, want %v", kinds(got), want)
	}
	if !slices.Equal(s.applied, []entity.DomainID{other, moved}) {
		t.Fatalf("applied %v, want the rows in order", s.applied)
	}
}

func TestPurgeIsDoneForADeletedDomainWaitForChildrenAndStaleForTheOthers(t *testing.T) {
	purged, waiting, other := newID(), newID(), newID()
	s := &fakeStore{purge: domain.PurgeResult{Purged: []entity.DomainID{purged}, WithChildren: []entity.DomainID{waiting}}}
	got, err := stepOf(t, s, "purge").Apply(t.Context(), rows(lifecycle.StatePurging, waiting, other, purged))
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if want := []reconcile.ResultKind{reconcile.Wait, reconcile.Stale, reconcile.Done}; !slices.Equal(kinds(got), want) {
		t.Fatalf("results = %v, want %v", kinds(got), want)
	}
}

func TestStepsReturnTheErrorOfTheStore(t *testing.T) {
	for _, phase := range []string{"begin_purge", "purge"} {
		t.Run(phase, func(t *testing.T) {
			boom := errors.New("boom")
			s := &fakeStore{err: boom}
			if _, err := stepOf(t, s, phase).Apply(t.Context(), rows(lifecycle.StateDeleted, newID())); !errors.Is(err, boom) {
				t.Fatalf("Apply = %v, want %v", err, boom)
			}
		})
	}
}
