package vfoldermachine_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/reconcile"
	vfoldermachine "github.com/lablup/backend.ai/internal/worker/machines/vfolder"
)

func newID() entity.VFolderID { return entity.NewID[entity.VFolderKind](uuid.Must(uuid.NewV7())) }

// fakeStore keeps the statuses and the failures the Machine writes.
type fakeStore struct {
	work       []vfolder.Work
	observed   map[entity.VFolderID]vfolder.Status
	op         vfolder.Operation
	registered []entity.VFolderID
	failures   []vfolder.Failure
	moved      []entity.VFolderID
	purge      vfolder.PurgeResult
}

func (f *fakeStore) Current(context.Context, []entity.VFolderID) ([]vfoldermachine.Row, error) {
	return nil, nil
}

func (f *fakeStore) CreateFolderCandidates(context.Context, time.Duration, time.Duration, int) ([]entity.VFolderID, error) {
	return nil, nil
}

func (f *fakeStore) CloneFolderCandidates(context.Context, time.Duration, time.Duration, int) ([]entity.VFolderID, error) {
	return nil, nil
}

func (f *fakeStore) PurgeFolderCandidates(context.Context, time.Duration, time.Duration, int) ([]entity.VFolderID, error) {
	return nil, nil
}

func (f *fakeStore) RunningCandidates(context.Context, lifecycle.State, int) ([]entity.VFolderID, error) {
	return nil, nil
}

func (f *fakeStore) FinishCreateCandidates(context.Context, time.Duration, time.Duration, int) ([]entity.VFolderID, error) {
	return nil, nil
}

func (f *fakeStore) FailCreateCandidates(context.Context, time.Duration, time.Duration, int) ([]entity.VFolderID, error) {
	return nil, nil
}

func (f *fakeStore) BeginPurgeCandidates(context.Context, lifecycle.State, vfolder.Backoff, int) ([]entity.VFolderID, error) {
	return nil, nil
}

func (f *fakeStore) PurgeCandidates(context.Context, time.Duration, time.Duration, int) ([]entity.VFolderID, error) {
	return nil, nil
}

func (f *fakeStore) Load(context.Context, []entity.VFolderID) ([]vfolder.Work, error) {
	return f.work, nil
}

func (f *fakeStore) Register(_ context.Context, _ vfolder.Operation, ids []entity.VFolderID) error {
	f.registered = append(f.registered, ids...)
	return nil
}

func (f *fakeStore) Observe(_ context.Context, op vfolder.Operation, statuses map[entity.VFolderID]vfolder.Status) error {
	f.op, f.observed = op, statuses
	return nil
}

func (f *fakeStore) RecordFailures(_ context.Context, _ lifecycle.State, _ string, failures []vfolder.Failure) error {
	f.failures = failures
	return nil
}

func (f *fakeStore) FinishCreate(context.Context, []entity.VFolderID) ([]entity.VFolderID, error) {
	return f.moved, nil
}

func (f *fakeStore) FailCreate(context.Context, []entity.VFolderID) ([]entity.VFolderID, error) {
	return f.moved, nil
}

func (f *fakeStore) BeginPurge(context.Context, lifecycle.State, []entity.VFolderID) ([]entity.VFolderID, error) {
	return f.moved, nil
}

func (f *fakeStore) Purge(context.Context, []entity.VFolderID) (vfolder.PurgeResult, error) {
	return f.purge, nil
}

// brokenProxy fails every request.
type brokenProxy struct{ *vfoldermachine.Fake }

func (brokenProxy) CreateFolder(context.Context, vfolder.FolderRequest) (vfolder.Status, error) {
	return vfolder.Status{}, errors.New("no route to the storage proxy")
}

func action(t *testing.T, m *vfoldermachine.Machine, phase string) reconcile.Action[lifecycle.State, lifecycle.DesiredState] {
	t.Helper()
	for _, a := range m.Actions() {
		if a.Phase() == phase {
			return a
		}
	}
	t.Fatalf("no action %s", phase)
	return nil
}

func step(t *testing.T, m *vfoldermachine.Machine, phase string, from lifecycle.State) reconcile.Step[lifecycle.State, lifecycle.DesiredState] {
	t.Helper()
	for _, s := range m.Steps() {
		if tr := s.Transition(); tr.Phase == phase && tr.From == from {
			return s
		}
	}
	t.Fatalf("no step %s from %s", phase, from)
	return nil
}

func rows(state lifecycle.State, desired lifecycle.DesiredState, ids ...entity.VFolderID) []vfoldermachine.Row {
	out := make([]vfoldermachine.Row, 0, len(ids))
	for _, id := range ids {
		out = append(out, vfoldermachine.Row{ID: id.Runtime(), State: state, Desired: desired})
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

func work(id entity.VFolderID) vfolder.Work {
	return vfolder.Work{ID: id, Folder: vfolder.Folder{QuotaScopeID: "project:x", VolumeName: "local", VFolderID: id}}
}

func TestCreateFolderReportsTheStatusOfTheStorageProxy(t *testing.T) {
	id := newID()
	for name, tc := range map[string]struct {
		reply func(string) vfolder.Status
		want  vfolder.Observed
	}{
		"succeeded": {nil, vfolder.ObservedSucceeded},
		"failed": {func(string) vfolder.Status {
			return vfolder.Status{State: vfolder.ObservedFailed, Code: "quota", Message: "no space"}
		}, vfolder.ObservedFailed},
	} {
		t.Run(name, func(t *testing.T) {
			s := &fakeStore{work: []vfolder.Work{work(id)}}
			proxy := vfoldermachine.NewFake()
			proxy.Reply = tc.reply
			m, err := vfoldermachine.New(s, proxy)
			if err != nil {
				t.Fatal(err)
			}
			res, err := action(t, m, vfolder.PhaseCreateFolder).Apply(t.Context(), rows(vfolder.StateCreating, lifecycle.NoRequest, id))
			if err != nil {
				t.Fatal(err)
			}
			if got := kinds(res); !slices.Equal(got, []reconcile.ResultKind{reconcile.Applied}) {
				t.Errorf("results = %v, want applied", got)
			}
			if len(s.registered) != 1 || s.registered[0] != id {
				t.Errorf("registered = %v, want the vfolder before the request", s.registered)
			}
			if st := s.observed[id]; st.State != tc.want || s.op != vfolder.OperationCreateFolder {
				t.Errorf("observed = %+v (%s), want %s", st, s.op, tc.want)
			}
		})
	}
}

func TestCreateFolderRetriesAnErrorOfTheStorageProxy(t *testing.T) {
	id := newID()
	s := &fakeStore{work: []vfolder.Work{work(id)}}
	m, err := vfoldermachine.New(s, brokenProxy{vfoldermachine.NewFake()})
	if err != nil {
		t.Fatal(err)
	}
	res, err := action(t, m, vfolder.PhaseCreateFolder).Apply(t.Context(), rows(vfolder.StateCreating, lifecycle.NoRequest, id))
	if err != nil {
		t.Fatal(err)
	}
	if got := kinds(res); !slices.Equal(got, []reconcile.ResultKind{reconcile.Retry}) {
		t.Errorf("results = %v, want retry", got)
	}
	if len(s.failures) != 1 || s.failures[0].ID != id || s.failures[0].Code != vfolder.CodeStorageUnavailable || s.observed != nil {
		t.Errorf("failures = %+v, observed = %+v", s.failures, s.observed)
	}
}

func TestCloneFolderFailsWithoutASource(t *testing.T) {
	id := newID()
	s := &fakeStore{work: []vfolder.Work{work(id)}}
	m, err := vfoldermachine.New(s, vfoldermachine.NewFake())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := action(t, m, vfolder.PhaseCloneFolder).Apply(t.Context(), rows(vfolder.StateCreating, lifecycle.NoRequest, id)); err != nil {
		t.Fatal(err)
	}
	if st := s.observed[id]; st.State != vfolder.ObservedFailed || s.op != vfolder.OperationCloneFolder {
		t.Errorf("observed = %+v (%s), want failed", st, s.op)
	}
}

func TestPurgeFolderRetriesAFailedDelete(t *testing.T) {
	id := newID()
	w := work(id)
	w.Folder.RelativePath = "ab/cd/folder"
	s := &fakeStore{work: []vfolder.Work{w}}
	proxy := vfoldermachine.NewFake()
	proxy.Reply = func(string) vfolder.Status { return vfolder.Status{State: vfolder.ObservedFailed, Code: "busy"} }
	m, err := vfoldermachine.New(s, proxy)
	if err != nil {
		t.Fatal(err)
	}
	res, err := action(t, m, vfolder.PhasePurgeFolder).Apply(t.Context(), rows(lifecycle.StatePurging, lifecycle.DesiredPurged, id))
	if err != nil {
		t.Fatal(err)
	}
	if got := kinds(res); !slices.Equal(got, []reconcile.ResultKind{reconcile.Retry}) || len(s.failures) != 1 || s.failures[0].Code != "busy" {
		t.Errorf("results = %v, failures = %+v", got, s.failures)
	}
}

func TestPurgeFolderSucceedsWithNoRequestWhenThereIsNoFolder(t *testing.T) {
	id := newID()
	s := &fakeStore{work: []vfolder.Work{work(id)}}
	proxy := vfoldermachine.NewFake()
	proxy.Reply = func(string) vfolder.Status { return vfolder.Status{State: vfolder.ObservedFailed, Code: "busy"} }
	m, err := vfoldermachine.New(s, proxy)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := action(t, m, vfolder.PhasePurgeFolder).Apply(t.Context(), rows(lifecycle.StatePurging, lifecycle.DesiredPurged, id)); err != nil {
		t.Fatal(err)
	}
	if st := s.observed[id]; st.State != vfolder.ObservedSucceeded || s.op != vfolder.OperationPurgeFolder {
		t.Errorf("observed = %+v (%s), want succeeded with no request", st, s.op)
	}
}

func TestPollRecordsAReportThatLeftRunning(t *testing.T) {
	id := newID()
	s := &fakeStore{work: []vfolder.Work{work(id)}}
	proxy := vfoldermachine.NewFake()
	calls := 0
	proxy.Reply = func(string) vfolder.Status {
		calls++
		return vfolder.Status{State: vfolder.ObservedRunning}
	}
	m, err := vfoldermachine.New(s, proxy)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := proxy.CreateFolder(t.Context(), vfolder.FolderRequest{OperationID: vfolder.OperationID(vfolder.OperationCreateFolder, id)}); err != nil {
		t.Fatal(err)
	}
	poll := action(t, m, "poll_create")
	res, err := poll.Apply(t.Context(), rows(vfolder.StateCreating, lifecycle.NoRequest, id))
	if err != nil || !slices.Equal(kinds(res), []reconcile.ResultKind{reconcile.Done}) || s.observed != nil {
		t.Fatalf("while running: results = %v, observed = %+v, %v", kinds(res), s.observed, err)
	}
	proxy.Reply = func(string) vfolder.Status { return vfolder.Status{State: vfolder.ObservedSucceeded} }
	done := vfoldermachine.NewFake()
	if _, err := done.CreateFolder(t.Context(), vfolder.FolderRequest{OperationID: vfolder.OperationID(vfolder.OperationCreateFolder, id)}); err != nil {
		t.Fatal(err)
	}
	m, err = vfoldermachine.New(s, done)
	if err != nil {
		t.Fatal(err)
	}
	res, err = action(t, m, "poll_create").Apply(t.Context(), rows(vfolder.StateCreating, lifecycle.NoRequest, id))
	if err != nil || !slices.Equal(kinds(res), []reconcile.ResultKind{reconcile.Applied}) || s.observed[id].State != vfolder.ObservedSucceeded {
		t.Errorf("after the report: results = %v, observed = %+v, %v", kinds(res), s.observed, err)
	}
	if calls != 1 {
		t.Errorf("reply calls = %d", calls)
	}
}

func TestStepsMoveTheVFolder(t *testing.T) {
	id, other := newID(), newID()
	s := &fakeStore{moved: []entity.VFolderID{id}}
	m, err := vfoldermachine.New(s, vfoldermachine.NewFake())
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		phase string
		from  lifecycle.State
	}{
		{vfolder.PhaseFinishCreate, vfolder.StateCreating},
		{vfolder.PhaseFailCreate, vfolder.StateCreating},
		{vfolder.PhaseBeginPurge, lifecycle.StateDeleted},
	} {
		res, err := step(t, m, tc.phase, tc.from).Apply(t.Context(), rows(tc.from, lifecycle.NoRequest, id, other))
		if err != nil {
			t.Fatal(err)
		}
		if got := kinds(res); !slices.Equal(got, []reconcile.ResultKind{reconcile.Done, reconcile.Stale}) {
			t.Errorf("%s: results = %v, want done and stale", tc.phase, got)
		}
	}
}

func TestPurgeAnswersEachOutcome(t *testing.T) {
	done, waiting, named, gone := newID(), newID(), newID(), newID()
	s := &fakeStore{purge: vfolder.PurgeResult{Purged: []entity.VFolderID{done}, Waiting: []entity.VFolderID{waiting}, WithModelCard: []entity.VFolderID{named}}}
	m, err := vfoldermachine.New(s, vfoldermachine.NewFake())
	if err != nil {
		t.Fatal(err)
	}
	res, err := step(t, m, vfolder.PhasePurge, lifecycle.StatePurging).Apply(t.Context(), rows(lifecycle.StatePurging, lifecycle.DesiredPurged, done, waiting, named, gone))
	if err != nil {
		t.Fatal(err)
	}
	want := []reconcile.ResultKind{reconcile.Done, reconcile.Wait, reconcile.Retry, reconcile.Stale}
	if got := kinds(res); !slices.Equal(got, want) {
		t.Errorf("results = %v, want %v", got, want)
	}
}

func TestFakeAnswersAgainAfterAFailedStatus(t *testing.T) {
	id := newID()
	fake := vfoldermachine.NewFake()
	fake.Reply = func(string) vfolder.Status { return vfolder.Status{State: vfolder.ObservedFailed, Code: "busy"} }
	req := vfolder.FolderRequest{OperationID: vfolder.OperationID(vfolder.OperationPurgeFolder, id)}
	if st, err := fake.PurgeFolder(t.Context(), req); err != nil || st.State != vfolder.ObservedFailed {
		t.Fatalf("first request = %+v, %v, want failed", st, err)
	}
	fake.Reply = nil
	if st, err := fake.PurgeFolder(t.Context(), req); err != nil || st.State != vfolder.ObservedSucceeded {
		t.Errorf("request after a failure = %+v, %v, want succeeded", st, err)
	}
}
