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

func newDirectoryID() entity.UserDirectoryID {
	return entity.NewFieldID[entity.UserDirectoryKind](uuid.Must(uuid.NewV7()))
}

func directoryWork(id entity.UserDirectoryID, uid uint32) vfolder.UserDirectoryWork {
	vf := newID()
	return vfolder.UserDirectoryWork{
		ID: id, UserID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), UID: uid,
		Folder: vfolder.Folder{QuotaScopeID: "project:x", VolumeName: "local", VFolderID: vf, RelativePath: "ab/cd"},
	}
}

// fakeDirectoryStore keeps what the Machine of the user directory writes.
type fakeDirectoryStore struct {
	work       []vfolder.UserDirectoryWork
	registered []vfolder.UserDirectoryWork
	reports    []vfolder.UserDirectoryReport
	failures   []vfolder.UserDirectoryFailure
	failPhase  string
	moved      []entity.UserDirectoryID
	// notCreating are the rows a fail moved before the registration.
	notCreating map[entity.UserDirectoryID]bool
}

func (f *fakeDirectoryStore) CurrentUserDirectories(context.Context, []entity.UserDirectoryID) ([]vfoldermachine.Row, error) {
	return nil, nil
}

func (f *fakeDirectoryStore) CreateUserDirectoryCandidates(context.Context, time.Duration, time.Duration, int) ([]entity.UserDirectoryID, error) {
	return nil, nil
}

func (f *fakeDirectoryStore) RunningUserDirectoryCandidates(context.Context, int) ([]entity.UserDirectoryID, error) {
	return nil, nil
}

func (f *fakeDirectoryStore) FinishUserDirectoryCandidates(context.Context, time.Duration, time.Duration, int) ([]entity.UserDirectoryID, error) {
	return nil, nil
}

func (f *fakeDirectoryStore) FailUserDirectoryCandidates(context.Context, time.Duration, time.Duration, int) ([]entity.UserDirectoryID, error) {
	return nil, nil
}

func (f *fakeDirectoryStore) LoadUserDirectories(context.Context, []entity.UserDirectoryID) ([]vfolder.UserDirectoryWork, error) {
	return f.work, nil
}

func (f *fakeDirectoryStore) RegisterUserDirectories(_ context.Context, works []vfolder.UserDirectoryWork) ([]vfolder.UserDirectoryWork, error) {
	var out []vfolder.UserDirectoryWork
	for _, w := range works {
		if !f.notCreating[w.ID] {
			out = append(out, w)
		}
	}
	f.registered = append(f.registered, out...)
	return out, nil
}

func (f *fakeDirectoryStore) ObserveUserDirectories(_ context.Context, reports []vfolder.UserDirectoryReport) error {
	f.reports = append(f.reports, reports...)
	return nil
}

func (f *fakeDirectoryStore) RecordUserDirectoryFailures(_ context.Context, phase string, failures []vfolder.UserDirectoryFailure) error {
	f.failPhase, f.failures = phase, failures
	return nil
}

func (f *fakeDirectoryStore) FinishUserDirectories(context.Context, []entity.UserDirectoryID) ([]entity.UserDirectoryID, error) {
	return f.moved, nil
}

func (f *fakeDirectoryStore) FailUserDirectories(context.Context, []entity.UserDirectoryID) ([]entity.UserDirectoryID, error) {
	return f.moved, nil
}

// directoryProxy is the Storage Proxy of a test: the fake, with the answer of its listing.
type directoryProxy struct {
	*vfoldermachine.Fake
	err     error
	listing []vfolder.Listing
	asked   []vfolder.UserDirectoryRequest
}

func (p *directoryProxy) CreateUserDirectory(ctx context.Context, req vfolder.UserDirectoryRequest) (vfolder.Status, error) {
	p.asked = append(p.asked, req)
	if p.err != nil {
		return vfolder.Status{}, p.err
	}
	return p.Fake.CreateUserDirectory(ctx, req)
}

func (p *directoryProxy) ListOperations(context.Context, []vfolder.OperationQuery) ([]vfolder.Listing, error) {
	return p.listing, nil
}

func directoryRows(state lifecycle.State, ids ...entity.UserDirectoryID) []vfoldermachine.Row {
	out := make([]vfoldermachine.Row, 0, len(ids))
	for _, id := range ids {
		out = append(out, vfoldermachine.Row{ID: entity.RuntimeID{Type: id.FieldType(), UUID: id.UUID()}, State: state})
	}
	return out
}

func directoryAction(t *testing.T, m *vfoldermachine.UserDirectoryMachine, phase string) reconcile.Action[lifecycle.State, lifecycle.DesiredState] {
	t.Helper()
	for _, a := range m.Actions() {
		if a.Phase() == phase {
			return a
		}
	}
	t.Fatalf("no action %s", phase)
	return nil
}

func TestTheUserDirectoryMachineHasTheStepsAndTheActionsOfTheBEP(t *testing.T) {
	m, err := vfoldermachine.NewUserDirectory(&fakeDirectoryStore{}, &directoryProxy{Fake: vfoldermachine.NewFake()})
	if err != nil {
		t.Fatal(err)
	}
	if m.Type() != vfolder.UserDirectoryType() {
		t.Errorf("type = %s, want the user directory", m.Type())
	}
	type key struct{ phase, from, to string }
	var steps []key
	for _, s := range m.Steps() {
		tr := s.Transition()
		steps = append(steps, key{tr.Phase, string(tr.From), string(tr.To)})
	}
	if want := []key{{"finish", "creating", "ready"}, {"fail", "creating", "failed"}}; !slices.Equal(steps, want) {
		t.Errorf("steps = %v, want %v", steps, want)
	}
	var phases []string
	for _, a := range m.Actions() {
		phases = append(phases, a.Phase())
		if a.State() != vfolder.StateCreating {
			t.Errorf("action %s runs in %s, want creating", a.Phase(), a.State())
		}
	}
	if want := []string{"create_user_directory", "poll_user_directory"}; !slices.Equal(phases, want) {
		t.Errorf("actions = %v, want %v", phases, want)
	}
}

func TestNewUserDirectoryRequiresItsStoreAndItsProxy(t *testing.T) {
	if _, err := vfoldermachine.NewUserDirectory(nil, &directoryProxy{Fake: vfoldermachine.NewFake()}); err == nil {
		t.Error("no store: want an error")
	}
	if _, err := vfoldermachine.NewUserDirectory(&fakeDirectoryStore{}, nil); err == nil {
		t.Error("no proxy: want an error")
	}
}

func TestCreateUserDirectoryRegistersAndRequestsWithTheUIDOfTheUser(t *testing.T) {
	id := newDirectoryID()
	w := directoryWork(id, 2001)
	s := &fakeDirectoryStore{work: []vfolder.UserDirectoryWork{w}}
	proxy := &directoryProxy{Fake: vfoldermachine.NewFake()}
	m, err := vfoldermachine.NewUserDirectory(s, proxy)
	if err != nil {
		t.Fatal(err)
	}
	res, err := directoryAction(t, m, vfolder.PhaseCreateUserDirectory).Apply(t.Context(), directoryRows(vfolder.StateCreating, id))
	if err != nil {
		t.Fatal(err)
	}
	if got := kinds(res); !slices.Equal(got, []reconcile.ResultKind{reconcile.Applied}) {
		t.Errorf("results = %v, want applied", got)
	}
	if len(s.registered) != 1 || s.registered[0].ID != id {
		t.Errorf("registered = %+v, want the user directory before the request", s.registered)
	}
	if len(proxy.asked) != 1 || proxy.asked[0].UID != 2001 || proxy.asked[0].UserID != w.UserID ||
		proxy.asked[0].OperationID != "create_user_directory:"+w.Folder.VFolderID.String()+":"+w.UserID.String() {
		t.Errorf("request = %+v, want the operation of the vfolder and the user, with the uid 2001", proxy.asked)
	}
	if len(s.reports) != 1 || s.reports[0].Status.State != vfolder.ObservedSucceeded {
		t.Errorf("reports = %+v, want one succeeded", s.reports)
	}
}

func TestCreateUserDirectoryOfAUserWithNoUIDFailsWithNoRequest(t *testing.T) {
	id := newDirectoryID()
	s := &fakeDirectoryStore{work: []vfolder.UserDirectoryWork{directoryWork(id, 0)}}
	proxy := &directoryProxy{Fake: vfoldermachine.NewFake()}
	m, err := vfoldermachine.NewUserDirectory(s, proxy)
	if err != nil {
		t.Fatal(err)
	}
	res, err := directoryAction(t, m, vfolder.PhaseCreateUserDirectory).Apply(t.Context(), directoryRows(vfolder.StateCreating, id))
	if err != nil {
		t.Fatal(err)
	}
	if got := kinds(res); !slices.Equal(got, []reconcile.ResultKind{reconcile.Applied}) {
		t.Errorf("results = %v, want applied", got)
	}
	if len(proxy.asked) != 0 {
		t.Errorf("requests = %+v, want none", proxy.asked)
	}
	if len(s.reports) != 1 || s.reports[0].Status.State != vfolder.ObservedFailed || s.reports[0].Status.Code != vfolder.CodeUIDMissing {
		t.Errorf("reports = %+v, want a failed status with %s", s.reports, vfolder.CodeUIDMissing)
	}
}

func TestCreateUserDirectoryRetriesAnErrorOfTheStorageProxyAndSkipsAMissingRow(t *testing.T) {
	id, gone := newDirectoryID(), newDirectoryID()
	s := &fakeDirectoryStore{work: []vfolder.UserDirectoryWork{directoryWork(id, 2001)}}
	m, err := vfoldermachine.NewUserDirectory(s, &directoryProxy{Fake: vfoldermachine.NewFake(), err: errors.New("no route to the storage proxy")})
	if err != nil {
		t.Fatal(err)
	}
	res, err := directoryAction(t, m, vfolder.PhaseCreateUserDirectory).Apply(t.Context(), directoryRows(vfolder.StateCreating, id, gone))
	if err != nil {
		t.Fatal(err)
	}
	if got := kinds(res); !slices.Equal(got, []reconcile.ResultKind{reconcile.Retry, reconcile.Stale}) {
		t.Errorf("results = %v, want retry and stale", got)
	}
	if len(s.failures) != 1 || s.failures[0].ID != id || s.failures[0].Code != vfolder.CodeStorageUnavailable || s.failPhase != vfolder.PhaseCreateUserDirectory {
		t.Errorf("failures = %+v (%s), want one of the storage in %s", s.failures, s.failPhase, vfolder.PhaseCreateUserDirectory)
	}
	if len(s.reports) != 0 {
		t.Errorf("reports = %+v, want none", s.reports)
	}
}

func TestPollUserDirectoryRecordsTheReportsThatLeftRunning(t *testing.T) {
	done, running, broken := newDirectoryID(), newDirectoryID(), newDirectoryID()
	wDone, wRunning, wBroken := directoryWork(done, 2001), directoryWork(running, 2001), directoryWork(broken, 2001)
	s := &fakeDirectoryStore{work: []vfolder.UserDirectoryWork{wDone, wRunning, wBroken}}
	proxy := &directoryProxy{Fake: vfoldermachine.NewFake(), listing: []vfolder.Listing{
		{ID: wDone.OperationID(), Status: vfolder.Status{ID: wDone.OperationID(), State: vfolder.ObservedFailed, Code: "owner_mismatch"}},
		{ID: wRunning.OperationID(), Status: vfolder.Status{ID: wRunning.OperationID(), State: vfolder.ObservedRunning}},
		{ID: wBroken.OperationID(), Err: errors.New("the state does not verify")},
	}}
	m, err := vfoldermachine.NewUserDirectory(s, proxy)
	if err != nil {
		t.Fatal(err)
	}
	res, err := directoryAction(t, m, vfolder.PhasePollUserDirectory).Apply(t.Context(), directoryRows(vfolder.StateCreating, done, running, broken))
	if err != nil {
		t.Fatal(err)
	}
	if got := kinds(res); !slices.Equal(got, []reconcile.ResultKind{reconcile.Applied, reconcile.Done, reconcile.Retry}) {
		t.Errorf("results = %v, want applied, done and retry", got)
	}
	if len(s.reports) != 1 || s.reports[0].Work.ID != done || s.reports[0].Status.Code != "owner_mismatch" {
		t.Errorf("reports = %+v, want the failed one only", s.reports)
	}
	if len(s.failures) != 1 || s.failures[0].ID != broken || s.failPhase != vfolder.PhasePollUserDirectory {
		t.Errorf("failures = %+v (%s), want the broken report in %s", s.failures, s.failPhase, vfolder.PhasePollUserDirectory)
	}
}

func TestPollUserDirectoryRequestsAgainForAListingToResend(t *testing.T) {
	id := newDirectoryID()
	w := directoryWork(id, 2001)
	s := &fakeDirectoryStore{work: []vfolder.UserDirectoryWork{w}}
	proxy := &directoryProxy{Fake: vfoldermachine.NewFake(), listing: []vfolder.Listing{{ID: w.OperationID(), Resend: true}}}
	m, err := vfoldermachine.NewUserDirectory(s, proxy)
	if err != nil {
		t.Fatal(err)
	}
	res, err := directoryAction(t, m, vfolder.PhasePollUserDirectory).Apply(t.Context(), directoryRows(vfolder.StateCreating, id))
	if err != nil {
		t.Fatal(err)
	}
	if got := kinds(res); !slices.Equal(got, []reconcile.ResultKind{reconcile.Applied}) {
		t.Errorf("results = %v, want applied", got)
	}
	if len(proxy.asked) != 1 || len(s.reports) != 1 || s.reports[0].Status.State != vfolder.ObservedSucceeded {
		t.Errorf("requests = %+v, reports = %+v, want one request and its status as the report", proxy.asked, s.reports)
	}
}

func TestTheStepsOfTheUserDirectoryAreDoneForTheRowsTheStoreMoved(t *testing.T) {
	a, b := newDirectoryID(), newDirectoryID()
	s := &fakeDirectoryStore{moved: []entity.UserDirectoryID{a}}
	m, err := vfoldermachine.NewUserDirectory(s, &directoryProxy{Fake: vfoldermachine.NewFake()})
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range m.Steps() {
		res, err := st.Apply(t.Context(), directoryRows(vfolder.StateCreating, a, b))
		if err != nil {
			t.Fatal(err)
		}
		if got := kinds(res); !slices.Equal(got, []reconcile.ResultKind{reconcile.Done, reconcile.Stale}) {
			t.Errorf("%s: results = %v, want done and stale", st.Transition().Phase, got)
		}
	}
}

func TestTheUserDirectoryMachineRefusesARowOfAnotherType(t *testing.T) {
	m, err := vfoldermachine.NewUserDirectory(&fakeDirectoryStore{}, &directoryProxy{Fake: vfoldermachine.NewFake()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Current(t.Context(), []entity.RuntimeID{newID().Runtime()}); err == nil {
		t.Error("Current of a vfolder: want an error")
	}
}

// A work whose row a fail moved before the registration is not requested.
func TestCreateUserDirectoryDoesNotRequestARowThatWasMoved(t *testing.T) {
	id := newDirectoryID()
	s := &fakeDirectoryStore{work: []vfolder.UserDirectoryWork{directoryWork(id, 2001)}, notCreating: map[entity.UserDirectoryID]bool{id: true}}
	proxy := &directoryProxy{Fake: vfoldermachine.NewFake()}
	m, err := vfoldermachine.NewUserDirectory(s, proxy)
	if err != nil {
		t.Fatal(err)
	}
	res, err := directoryAction(t, m, vfolder.PhaseCreateUserDirectory).Apply(t.Context(), directoryRows(vfolder.StateCreating, id))
	if err != nil {
		t.Fatal(err)
	}
	if got := kinds(res); !slices.Equal(got, []reconcile.ResultKind{reconcile.Stale}) {
		t.Errorf("results = %v, want stale", got)
	}
	if len(proxy.asked) != 0 || len(s.reports) != 0 {
		t.Errorf("requests = %+v, reports = %+v, want none", proxy.asked, s.reports)
	}
}
