package app_test

import (
	"bytes"
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/storageproxy"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/reconcile"
	vfoldermachine "github.com/lablup/backend.ai/internal/worker/machines/vfolder"
	"github.com/lablup/backend.ai/internal/worker/storageproxyclient"
	"github.com/lablup/backend.ai/internal/worker/storageproxyclient/clienttest"
)

const proxyPath = "ab/cd/folder"

type keySource struct{ keys []storageproxy.Key }

func (k keySource) WorkerKeys(context.Context, uuid.UUID) ([]storageproxy.Key, error) {
	return k.keys, nil
}

func newVFolderID() entity.VFolderID {
	return entity.NewID[entity.VFolderKind](uuid.Must(uuid.NewV7()))
}

// vfolderStore gives the Machine its work and keeps what the Machine writes. A method it does
// not have is not called by these tests.
type vfolderStore struct {
	vfoldermachine.Store
	work     []vfolder.Work
	observed map[entity.VFolderID]vfolder.Status
	op       vfolder.Operation
	failures []vfolder.Failure
	moved    []entity.VFolderID
}

func (f *vfolderStore) Load(context.Context, []entity.VFolderID) ([]vfolder.Work, error) {
	return f.work, nil
}

func (f *vfolderStore) Register(context.Context, vfolder.Operation, []entity.VFolderID) error {
	return nil
}

func (f *vfolderStore) Observe(_ context.Context, op vfolder.Operation, statuses map[entity.VFolderID]vfolder.Status) error {
	f.op, f.observed = op, statuses
	return nil
}

func (f *vfolderStore) RecordFailures(_ context.Context, _ lifecycle.State, _ string, failures []vfolder.Failure) error {
	f.failures = failures
	return nil
}

func (f *vfolderStore) FinishCreate(context.Context, []entity.VFolderID) ([]entity.VFolderID, error) {
	return f.moved, nil
}

func vfolderAction(t *testing.T, m *vfoldermachine.Machine, phase string) reconcile.Action[lifecycle.State, lifecycle.DesiredState] {
	t.Helper()
	for _, a := range m.Actions() {
		if a.Phase() == phase {
			return a
		}
	}
	t.Fatalf("no action %s", phase)
	return nil
}

func vfolderStep(t *testing.T, m *vfoldermachine.Machine, phase string, from lifecycle.State) reconcile.Step[lifecycle.State, lifecycle.DesiredState] {
	t.Helper()
	for _, s := range m.Steps() {
		if tr := s.Transition(); tr.Phase == phase && tr.From == from {
			return s
		}
	}
	t.Fatalf("no step %s from %s", phase, from)
	return nil
}

func vfolderRows(state lifecycle.State, desired lifecycle.DesiredState, ids ...entity.VFolderID) []vfoldermachine.Row {
	out := make([]vfoldermachine.Row, 0, len(ids))
	for _, id := range ids {
		out = append(out, vfoldermachine.Row{ID: id.Runtime(), State: state, Desired: desired})
	}
	return out
}

func localWork(id entity.VFolderID) vfolder.Work {
	return vfolder.Work{ID: id, Folder: vfolder.Folder{QuotaScopeID: "project:x", VolumeName: "local", VFolderID: id}}
}

// recordingStore keeps every status the Machine observes, by vfolder.
type recordingStore struct {
	*vfolderStore
	all map[entity.VFolderID]vfolder.Status
}

func (r *recordingStore) Observe(ctx context.Context, op vfolder.Operation, statuses map[entity.VFolderID]vfolder.Status) error {
	for id, st := range statuses {
		r.all[id] = st
	}
	return r.vfolderStore.Observe(ctx, op, statuses)
}

type proxyEnv struct {
	t      *testing.T
	server *clienttest.Server
	now    time.Time
	client *storageproxyclient.Client
}

func newProxyEnv(t *testing.T) *proxyEnv {
	t.Helper()
	key, err := storageproxy.NewKey(2, bytes.Repeat([]byte{'b'}, 32))
	if err != nil {
		t.Fatal(err)
	}
	e := &proxyEnv{t: t, server: clienttest.New(t, key), now: time.Unix(1_800_000_000, 0)}
	e.server.SetClock(func() time.Time { return e.now })
	e.client, err = storageproxyclient.New([]storageproxyclient.Config{{
		ID: e.server.ID, Name: "sp", URL: e.server.URL, Token: clienttest.Token, RequesterUID: 1000, Volumes: []string{clienttest.Volume},
	}}, keySource{[]storageproxy.Key{key}}, storageproxyclient.Options{Now: func() time.Time { return e.now }, Attempts: &storageproxyclient.MemoryAttempts{}})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func proxyWork(id entity.VFolderID) vfolder.Work {
	return vfolder.Work{ID: id, MaxQuotaScopeSize: 100, Folder: vfolder.Folder{
		QuotaScopeID: "user:" + uuid.Must(uuid.NewV7()).String(), VolumeName: clienttest.Volume, VFolderID: id,
	}}
}

func (e *proxyEnv) succeed(op string, attempt int) {
	st := e.server.State(op, attempt, storageproxy.StateSucceeded)
	st.RelativePath = proxyPath
	e.server.SetState(e.server.Signer, st)
}

func TestMachineCreateWaitsForTheStorageProxyAndRecordsThePath(t *testing.T) {
	t.Parallel()
	e := newProxyEnv(t)
	id := newVFolderID()
	s := &vfolderStore{work: []vfolder.Work{proxyWork(id)}}
	m, err := vfoldermachine.New(s, e.client)
	if err != nil {
		t.Fatal(err)
	}
	creating := vfolderRows(vfolder.StateCreating, lifecycle.NoRequest, id)
	op := vfolder.OperationID(vfolder.OperationCreateFolder, id)

	// The Storage Proxy does not answer: the vfolder stays creating and the request is asked again.
	e.server.SetDown(true)
	res, err := vfolderAction(t, m, vfolder.PhaseCreateFolder).Apply(t.Context(), creating)
	if err != nil || !slices.Equal(resultKinds(res), []reconcile.ResultKind{reconcile.Retry}) {
		t.Fatalf("create while down: results = %v, %v, want retry", resultKinds(res), err)
	}
	if len(s.failures) != 1 || s.failures[0].Code != vfolder.CodeStorageUnavailable || s.observed != nil {
		t.Fatalf("failures = %+v, observed = %+v, want a failure row and no report", s.failures, s.observed)
	}

	// It returns: the request is made and reported running.
	e.server.SetDown(false)
	res, err = vfolderAction(t, m, vfolder.PhaseCreateFolder).Apply(t.Context(), creating)
	if err != nil || !slices.Equal(resultKinds(res), []reconcile.ResultKind{reconcile.Done}) || s.observed[id].State != vfolder.ObservedRunning {
		t.Fatalf("create after it returned: results = %v, observed = %+v, %v", resultKinds(res), s.observed, err)
	}

	// The report that it succeeded carries the path the Machine records, and the vfolder finishes.
	e.succeed(op, 1)
	res, err = vfolderAction(t, m, "poll_create").Apply(t.Context(), creating)
	if err != nil || !slices.Equal(resultKinds(res), []reconcile.ResultKind{reconcile.Applied}) {
		t.Fatalf("poll: results = %v, %v, want applied", resultKinds(res), err)
	}
	if st := s.observed[id]; st.State != vfolder.ObservedSucceeded || st.RelativePath != proxyPath || s.op != vfolder.OperationCreateFolder {
		t.Fatalf("observed = %+v (%s), want succeeded with the path", st, s.op)
	}
	s.work[0].Folder.RelativePath = proxyPath
	s.moved = []entity.VFolderID{id}
	res, err = vfolderStep(t, m, vfolder.PhaseFinishCreate, vfolder.StateCreating).Apply(t.Context(), creating)
	if err != nil || !slices.Equal(resultKinds(res), []reconcile.ResultKind{reconcile.Done}) {
		t.Errorf("finish_create: results = %v, %v, want done", resultKinds(res), err)
	}
}

func TestMachinePollFailsOnlyTheOperationWithABadState(t *testing.T) {
	t.Parallel()
	e := newProxyEnv(t)
	good, bad := newVFolderID(), newVFolderID()
	s := &recordingStore{vfolderStore: &vfolderStore{work: []vfolder.Work{proxyWork(good), proxyWork(bad)}}, all: map[entity.VFolderID]vfolder.Status{}}
	m, err := vfoldermachine.New(s, e.client)
	if err != nil {
		t.Fatal(err)
	}
	creating := vfolderRows(vfolder.StateCreating, lifecycle.NoRequest, good, bad)
	if _, err := vfolderAction(t, m, vfolder.PhaseCreateFolder).Apply(t.Context(), creating); err != nil {
		t.Fatal(err)
	}
	s.all = map[entity.VFolderID]vfolder.Status{}
	e.succeed(vfolder.OperationID(vfolder.OperationCreateFolder, good), 1)
	forged := e.server.State(vfolder.OperationID(vfolder.OperationCreateFolder, bad), 1, storageproxy.StateSucceeded)
	forged.RelativePath = proxyPath
	other, err := storageproxy.NewKey(2, bytes.Repeat([]byte{'x'}, 32))
	if err != nil {
		t.Fatal(err)
	}
	e.server.SetState(other, forged)

	res, err := vfolderAction(t, m, "poll_create").Apply(t.Context(), creating)
	if err != nil {
		t.Fatalf("poll = %v, want no error: a bad state fails its own vfolder", err)
	}
	if !slices.Equal(resultKinds(res), []reconcile.ResultKind{reconcile.Applied, reconcile.Retry}) {
		t.Fatalf("results = %v, want applied for the good one and retry for the forged one", resultKinds(res))
	}
	if st, ok := s.all[good]; !ok || st.State != vfolder.ObservedSucceeded {
		t.Errorf("the good vfolder = %+v, want succeeded", st)
	}
	if _, ok := s.all[bad]; ok {
		t.Errorf("the forged state was recorded: %+v", s.all[bad])
	}
	if len(s.failures) != 1 || s.failures[0].ID != bad {
		t.Errorf("failures = %+v, want one failure row of the forged vfolder", s.failures)
	}
}

func TestMachineAWorkerThatStaysDownPastTheTTLThenReturnsReachesReady(t *testing.T) {
	t.Parallel()
	e := newProxyEnv(t)
	id := newVFolderID()
	s := &vfolderStore{work: []vfolder.Work{proxyWork(id)}}
	m, err := vfoldermachine.New(s, e.client)
	if err != nil {
		t.Fatal(err)
	}
	creating := vfolderRows(vfolder.StateCreating, lifecycle.NoRequest, id)
	op := vfolder.OperationID(vfolder.OperationCreateFolder, id)

	if _, err := vfolderAction(t, m, vfolder.PhaseCreateFolder).Apply(t.Context(), creating); err != nil || s.observed[id].State != vfolder.ObservedRunning {
		t.Fatalf("create: observed = %+v, %v", s.observed, err)
	}
	// The Storage Proxy worker stops and the request expires with nothing claiming it.
	e.server.SetHeartbeat(e.now)
	e.now = e.now.Add(2 * time.Hour)
	s.observed = nil
	res, err := vfolderAction(t, m, "poll_create").Apply(t.Context(), creating)
	if err != nil || !slices.Equal(resultKinds(res), []reconcile.ResultKind{reconcile.Done}) || s.observed != nil || len(e.server.Seen()) != 1 {
		t.Fatalf("poll while the worker is down: results = %v, observed = %+v, requests = %d, %v, want done and nothing else", resultKinds(res), s.observed, len(e.server.Seen()), err)
	}

	// The worker returns: the poll asks for the request again with the next attempt.
	e.server.SetHeartbeat(time.Time{})
	res, err = vfolderAction(t, m, "poll_create").Apply(t.Context(), creating)
	if err != nil || !slices.Equal(resultKinds(res), []reconcile.ResultKind{reconcile.Done}) || s.observed != nil {
		t.Fatalf("poll after the worker returned: results = %v, observed = %+v, %v, want done with the request made again", resultKinds(res), s.observed, err)
	}
	if seen := e.server.Seen(); len(seen) != 2 || seen[1].Attempt != 2 || seen[1].ExpiresAt <= e.now.Unix() {
		t.Fatalf("requests = %+v, want attempt 2 with an expiry in the future", seen)
	}

	// The worker runs it: the vfolder gets its path and finishes.
	e.succeed(op, 2)
	res, err = vfolderAction(t, m, "poll_create").Apply(t.Context(), creating)
	if err != nil || !slices.Equal(resultKinds(res), []reconcile.ResultKind{reconcile.Applied}) || s.observed[id].RelativePath != proxyPath {
		t.Fatalf("poll after the run: results = %v, observed = %+v, %v", resultKinds(res), s.observed, err)
	}
	s.work[0].Folder.RelativePath = proxyPath
	s.moved = []entity.VFolderID{id}
	if res, err := vfolderStep(t, m, vfolder.PhaseFinishCreate, vfolder.StateCreating).Apply(t.Context(), creating); err != nil || !slices.Equal(resultKinds(res), []reconcile.ResultKind{reconcile.Done}) {
		t.Errorf("finish_create: results = %v, %v, want done", resultKinds(res), err)
	}
}

func TestMachineATransientFailureIsRequestedAgainAndNotFailed(t *testing.T) {
	t.Parallel()
	e := newProxyEnv(t)
	id := newVFolderID()
	s := &vfolderStore{work: []vfolder.Work{proxyWork(id)}}
	m, err := vfoldermachine.New(s, e.client)
	if err != nil {
		t.Fatal(err)
	}
	creating := vfolderRows(vfolder.StateCreating, lifecycle.NoRequest, id)
	if _, err := vfolderAction(t, m, vfolder.PhaseCreateFolder).Apply(t.Context(), creating); err != nil {
		t.Fatal(err)
	}
	s.observed = nil
	failed := e.server.State(vfolder.OperationID(vfolder.OperationCreateFolder, id), 1, storageproxy.StateFailed)
	failed.ErrorCode = "interrupted"
	e.server.SetState(e.server.Signer, failed)
	// The failed attempt is waited out for its backoff: no failed report, no new request.
	res, err := vfolderAction(t, m, "poll_create").Apply(t.Context(), creating)
	if err != nil || !slices.Equal(resultKinds(res), []reconcile.ResultKind{reconcile.Done}) || s.observed != nil || len(e.server.Seen()) != 1 {
		t.Fatalf("poll within the backoff: results = %v, observed = %+v, %v, want done, no failed report and no request", resultKinds(res), s.observed, err)
	}
	e.now = e.now.Add(time.Minute)
	res, err = vfolderAction(t, m, "poll_create").Apply(t.Context(), creating)
	if err != nil || !slices.Equal(resultKinds(res), []reconcile.ResultKind{reconcile.Done}) || s.observed != nil {
		t.Fatalf("poll: results = %v, observed = %+v, %v, want done and no failed report", resultKinds(res), s.observed, err)
	}
	if seen := e.server.Seen(); len(seen) != 2 || seen[1].Attempt != 2 {
		t.Errorf("requests = %+v, want attempt 2", seen)
	}

	// A final failure is reported as failed.
	failed2 := e.server.State(vfolder.OperationID(vfolder.OperationCreateFolder, id), 2, storageproxy.StateFailed)
	failed2.ErrorCode = "quota_exceeded"
	e.server.SetState(e.server.Signer, failed2)
	res, err = vfolderAction(t, m, "poll_create").Apply(t.Context(), creating)
	if err != nil || !slices.Equal(resultKinds(res), []reconcile.ResultKind{reconcile.Applied}) || s.observed[id].State != vfolder.ObservedFailed || s.observed[id].Code != "quota_exceeded" {
		t.Errorf("poll after a final failure: results = %v, observed = %+v, %v", resultKinds(res), s.observed, err)
	}
}

func TestMachineFinishCreateNeedsThePathOnAVolumeAStorageProxyServes(t *testing.T) {
	t.Parallel()
	e := newProxyEnv(t)
	id := newVFolderID()
	s := &vfolderStore{work: []vfolder.Work{proxyWork(id)}, moved: []entity.VFolderID{id}}
	m, err := vfoldermachine.New(s, e.client)
	if err != nil {
		t.Fatal(err)
	}
	creating := vfolderRows(vfolder.StateCreating, lifecycle.NoRequest, id)
	finish := vfolderStep(t, m, vfolder.PhaseFinishCreate, vfolder.StateCreating)

	res, err := finish.Apply(t.Context(), creating)
	if err != nil || !slices.Equal(resultKinds(res), []reconcile.ResultKind{reconcile.Retry}) {
		t.Fatalf("finish_create with no path: results = %v, %v, want retry", resultKinds(res), err)
	}
	if len(s.failures) != 1 || s.failures[0].Code != vfolder.CodePathMissing {
		t.Errorf("failures = %+v, want the failure row of the missing path", s.failures)
	}
	s.work[0].Folder.RelativePath = proxyPath
	if res, err := finish.Apply(t.Context(), creating); err != nil || !slices.Equal(resultKinds(res), []reconcile.ResultKind{reconcile.Done}) {
		t.Errorf("finish_create with the path: results = %v, %v, want done", resultKinds(res), err)
	}

	// A volume that the fake serves has no path, and finishes.
	fake, err := vfoldermachine.New(&vfolderStore{work: []vfolder.Work{localWork(id)}, moved: []entity.VFolderID{id}}, vfoldermachine.NewFake())
	if err != nil {
		t.Fatal(err)
	}
	if res, err := vfolderStep(t, fake, vfolder.PhaseFinishCreate, vfolder.StateCreating).Apply(t.Context(), creating); err != nil || !slices.Equal(resultKinds(res), []reconcile.ResultKind{reconcile.Done}) {
		t.Errorf("finish_create on the fake: results = %v, %v, want done", resultKinds(res), err)
	}
}

func TestMachinePurgeOfAFolderWhoseSucceededPathIsMissingIsAnError(t *testing.T) {
	t.Parallel()
	e := newProxyEnv(t)
	id := newVFolderID()
	w := proxyWork(id)
	w.PathMissing = true
	s := &vfolderStore{work: []vfolder.Work{w}}
	m, err := vfoldermachine.New(s, e.client)
	if err != nil {
		t.Fatal(err)
	}
	purging := vfolderRows(vfolder.StateCreating, lifecycle.NoRequest, id)
	res, err := vfolderAction(t, m, vfolder.PhasePurgeFolder).Apply(t.Context(), purging)
	if err != nil || !slices.Equal(resultKinds(res), []reconcile.ResultKind{reconcile.Retry}) {
		t.Fatalf("purge with a missing path: results = %v, %v, want retry", resultKinds(res), err)
	}
	if len(s.failures) != 1 || s.failures[0].Code != vfolder.CodeStorageUnavailable {
		t.Errorf("failures = %+v, want one failure row", s.failures)
	}
	if len(s.observed) != 0 || len(e.server.Seen()) != 0 {
		t.Errorf("observed = %+v, requests = %+v, want neither: no request and no success", s.observed, e.server.Seen())
	}
}

func TestMachinePurgeOfAFailedCreateOnAProxyVolumeNeedsNoRequest(t *testing.T) {
	t.Parallel()
	e := newProxyEnv(t)
	id := newVFolderID()
	s := &vfolderStore{work: []vfolder.Work{proxyWork(id)}}
	m, err := vfoldermachine.New(s, e.client)
	if err != nil {
		t.Fatal(err)
	}
	creating := vfolderRows(vfolder.StateCreating, lifecycle.NoRequest, id)
	if _, err := vfolderAction(t, m, vfolder.PhaseCreateFolder).Apply(t.Context(), creating); err != nil {
		t.Fatal(err)
	}
	failed := e.server.State(vfolder.OperationID(vfolder.OperationCreateFolder, id), 1, storageproxy.StateFailed)
	failed.ErrorCode = "quota_exceeded"
	e.server.SetState(e.server.Signer, failed)
	if res, err := vfolderAction(t, m, "poll_create").Apply(t.Context(), creating); err != nil || !slices.Equal(resultKinds(res), []reconcile.ResultKind{reconcile.Applied}) || s.observed[id].State != vfolder.ObservedFailed {
		t.Fatalf("poll: results = %v, observed = %+v, %v, want the create failed", resultKinds(res), s.observed, err)
	}

	// The create never succeeded: the vfolder has no folder, no path and no path to be missing.
	s.observed = nil
	purging := vfolderRows(vfolder.StateCreating, lifecycle.NoRequest, id)
	res, err := vfolderAction(t, m, vfolder.PhasePurgeFolder).Apply(t.Context(), purging)
	if err != nil || !slices.Equal(resultKinds(res), []reconcile.ResultKind{reconcile.Applied}) || s.observed[id].State != vfolder.ObservedSucceeded {
		t.Fatalf("purge of a failed create: results = %v, observed = %+v, %v, want applied as succeeded", resultKinds(res), s.observed, err)
	}
	if seen := e.server.Seen(); len(seen) != 1 {
		t.Errorf("requests = %+v, want only the create", seen)
	}
}
