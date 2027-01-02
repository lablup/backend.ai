package sessionmachine_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/reconcile"
	sessionmachine "github.com/lablup/backend.ai/internal/worker/machines/session"
)

func newSession() entity.SessionID {
	return entity.NewID[entity.SessionKind](uuid.Must(uuid.NewV7()))
}

func kernelType() entity.Type { return entity.KernelKind{}.FieldType() }

func newKernel() entity.KernelID {
	return entity.NewFieldID[entity.KernelKind](uuid.Must(uuid.NewV7()))
}

// fakeStore returns the facts it is given and keeps the arguments.
type fakeStore struct {
	outcome  session.Outcome
	kernels  session.KernelOutcome
	answers  session.ActionOutcome
	images   []session.KernelRequest
	requests []session.KernelRequest
	refs     []session.KernelRef
	targets  []session.KernelTarget
	changed  []entity.KernelID
	err      error

	recorded session.Answers
	reports  []session.KernelReport
	released []entity.KernelID
	scan     session.Scan
	applied  time.Duration
}

func (f *fakeStore) Current(context.Context, []entity.SessionID) ([]sessionmachine.Row, error) {
	return nil, f.err
}

func (f *fakeStore) Candidates(_ context.Context, _ session.Transition, sc session.Scan) ([]entity.SessionID, error) {
	f.scan = sc
	return nil, f.err
}

func (f *fakeStore) Apply(_ context.Context, _ session.Transition, _ []entity.SessionID, waitTimeout time.Duration) (session.Outcome, error) {
	f.applied = waitTimeout
	return f.outcome, f.err
}

func (f *fakeStore) CurrentKernels(context.Context, []entity.KernelID) ([]sessionmachine.KernelRow, error) {
	return nil, f.err
}

func (f *fakeStore) KernelCandidates(context.Context, session.KernelTransition, session.Scan) ([]entity.KernelID, error) {
	return nil, f.err
}

func (f *fakeStore) ApplyKernel(context.Context, session.KernelTransition, []entity.KernelID) (session.KernelOutcome, error) {
	return f.kernels, f.err
}

func (f *fakeStore) ActionCandidates(context.Context, session.ActionScan) ([]entity.SessionID, error) {
	return nil, f.err
}

func (f *fakeStore) PrepareRequests(context.Context, []entity.SessionID) ([]session.KernelRequest, error) {
	return f.images, f.err
}

func (f *fakeStore) KernelRequests(context.Context, []entity.SessionID) ([]session.KernelRequest, error) {
	return f.requests, f.err
}

func (f *fakeStore) TerminateRequests(context.Context, []entity.SessionID) ([]session.KernelRef, error) {
	return f.refs, f.err
}

func (f *fakeStore) KernelTargets(context.Context, []entity.KernelID) ([]session.KernelTarget, error) {
	return f.targets, f.err
}

func (f *fakeStore) RecordAnswers(_ context.Context, a session.Answers) (session.ActionOutcome, error) {
	f.recorded = a
	return f.answers, f.err
}

func (f *fakeStore) ObserveCandidates(context.Context, session.ObserveScan) ([]entity.KernelID, error) {
	return nil, f.err
}

func (f *fakeStore) ReleaseCandidates(context.Context, session.ObserveScan) ([]entity.KernelID, error) {
	return nil, f.err
}

func (f *fakeStore) MarkReleased(_ context.Context, ids []entity.KernelID) error {
	f.released = append(f.released, ids...)
	return f.err
}

func (f *fakeStore) RecordObservations(_ context.Context, r []session.KernelReport) ([]entity.KernelID, error) {
	f.reports = r
	return f.changed, f.err
}

// fakeRuntime answers every request with reply and err, and reports what it is given.
type fakeRuntime struct {
	reply   session.Reply
	err     error
	reports []session.KernelReport
	asked   int
	// releases are the targets of the run releases it got, which answer releaseErr.
	releases   []session.KernelTarget
	releaseErr error
	// held are the kernels the runtime has although a report says absent, and confirmErr fails
	// the read that tells.
	held       []string
	confirmErr error
	// unread are the kernels the runtime cannot read.
	unread []string
}

func (r *fakeRuntime) ConfirmAbsent(_ context.Context, targets []session.KernelTarget) ([]session.KernelAbsence, error) {
	var out []session.KernelAbsence
	for _, t := range targets {
		if !slices.Contains(r.unread, t.Name) {
			out = append(out, session.KernelAbsence{Name: t.Name, Absent: !slices.Contains(r.held, t.Name)})
		}
	}
	return out, r.confirmErr
}

func (r *fakeRuntime) PrepareKernel(context.Context, session.KernelRequest) (session.Reply, error) {
	r.asked++
	return r.reply, r.err
}

func (r *fakeRuntime) CreateKernel(context.Context, session.KernelRequest) (session.Reply, error) {
	r.asked++
	return r.reply, r.err
}

func (r *fakeRuntime) TerminateKernel(context.Context, session.KernelTarget) error {
	r.asked++
	return r.err
}

func (r *fakeRuntime) ReleaseSession(_ context.Context, t session.KernelTarget) error {
	r.releases = append(r.releases, t)
	return r.releaseErr
}

func (r *fakeRuntime) Observe(context.Context, []session.KernelTarget) ([]session.KernelReport, error) {
	return r.reports, r.err
}

func kinds(rs []reconcile.Result) []reconcile.ResultKind {
	out := make([]reconcile.ResultKind, 0, len(rs))
	for _, r := range rs {
		out = append(out, r.Kind)
	}
	return out
}

func sessionRows(state session.State, ids ...entity.SessionID) []sessionmachine.Row {
	out := make([]sessionmachine.Row, 0, len(ids))
	for _, id := range ids {
		out = append(out, sessionmachine.Row{ID: id.Runtime(), State: state})
	}
	return out
}

func stepOf(t *testing.T, m *sessionmachine.Machine, phase string, from session.State) reconcile.Step[session.State, session.DesiredState] {
	t.Helper()
	for _, s := range m.Steps() {
		if tr := s.Transition(); tr.Phase == phase && tr.From == from {
			return s
		}
	}
	t.Fatalf("no step %s from %s", phase, from)
	return nil
}

func TestMachineHasAStepForEachTransition(t *testing.T) {
	m, err := sessionmachine.New(&fakeStore{}, sessionmachine.Options{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if m.Type() != "session" {
		t.Fatalf("Type = %s, want session", m.Type())
	}
	var got, want []string
	for _, s := range m.Steps() {
		got = append(got, s.Transition().Phase+"/"+string(s.Transition().From)+"/"+string(s.Transition().Desired))
	}
	for _, tr := range session.Transitions() {
		want = append(want, tr.Phase+"/"+string(tr.From)+"/"+string(tr.Desired))
	}
	if !slices.Equal(got, want) {
		t.Fatalf("steps = %v, want %v", got, want)
	}
}

func TestNewRejectsANilStore(t *testing.T) {
	if _, err := sessionmachine.New(nil, sessionmachine.Options{}); err == nil {
		t.Fatal("New(nil) = nil error")
	}
	if _, err := sessionmachine.NewKernel(nil); err == nil {
		t.Fatal("NewKernel(nil) = nil error")
	}
}

func TestStepsPassTheWaitTimeoutOfTheOptionsOrItsDefault(t *testing.T) {
	for _, c := range []struct {
		opts sessionmachine.Options
		want time.Duration
	}{{sessionmachine.Options{}, sessionmachine.DefaultWaitTimeout}, {sessionmachine.Options{WaitTimeout: time.Minute}, time.Minute}} {
		s := &fakeStore{}
		m, err := sessionmachine.New(s, c.opts)
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		fail := stepOf(t, m, session.PhaseFail, session.StatePreparing)
		if _, err := fail.Candidates(context.Background(), reconcile.Backoff{}, 1); err != nil {
			t.Fatalf("Candidates: %v", err)
		}
		if s.scan.WaitTimeout != c.want {
			t.Fatalf("scan wait timeout = %s, want %s", s.scan.WaitTimeout, c.want)
		}
		if _, err := fail.Apply(context.Background(), sessionRows(session.StatePreparing, newSession())); err != nil {
			t.Fatalf("Apply: %v", err)
		}
		if s.applied != c.want {
			t.Fatalf("apply wait timeout = %s, want %s", s.applied, c.want)
		}
	}
}

func TestNewRejectsANegativeWaitTimeout(t *testing.T) {
	if _, err := sessionmachine.New(&fakeStore{}, sessionmachine.Options{WaitTimeout: -time.Second}); err == nil {
		t.Fatal("New with a negative wait timeout = nil error")
	}
}

func TestObserveKeepsAnAbsentReportWithAWaitReasonOnlyWhileWaiting(t *testing.T) {
	for _, c := range []struct {
		state session.KernelState
		want  session.ObservedState
	}{
		{session.KernelPreparing, session.ObservedAbsent},
		{session.KernelCreating, session.ObservedAbsent},
		{session.KernelRunning, session.ObservedTerminated},
		{session.KernelTerminating, session.ObservedTerminated},
	} {
		k := newKernel()
		s := &fakeStore{changed: []entity.KernelID{k}, targets: []session.KernelTarget{{Name: k.String()}}}
		rt := &fakeRuntime{reports: []session.KernelReport{{Name: k.String(), State: session.ObservedAbsent, WaitReason: "ImagePullBackOff", At: time.Now()}}}
		set, err := sessionmachine.Actions(s, rt)
		if err != nil {
			t.Fatalf("Actions: %v", err)
		}
		for _, a := range set.Kernels {
			if a.State() != c.state {
				continue
			}
			rows := []sessionmachine.KernelRow{{ID: entity.RuntimeID{Type: kernelType(), UUID: k.UUID()}, State: c.state}}
			if _, err := a.Apply(context.Background(), rows); err != nil {
				t.Fatalf("%s: Apply: %v", c.state, err)
			}
		}
		if len(s.reports) != 1 || s.reports[0].State != c.want {
			t.Fatalf("%s: recorded = %+v, want one report in state %s", c.state, s.reports, c.want)
		}
	}
}

func TestScheduleIsDoneForAPlacedSessionWaitForAWaitingOneAndStaleForTheOthers(t *testing.T) {
	placed, waiting, gone := newSession(), newSession(), newSession()
	s := &fakeStore{outcome: session.Outcome{Moved: []entity.SessionID{placed}, Waiting: []entity.SessionID{waiting}}}
	m, err := sessionmachine.New(s, sessionmachine.Options{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	got, err := stepOf(t, m, session.PhaseSchedule, session.StatePending).Apply(context.Background(),
		sessionRows(session.StatePending, placed, waiting, gone))
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	want := []reconcile.ResultKind{reconcile.Done, reconcile.Wait, reconcile.Stale}
	if !slices.Equal(kinds(got), want) {
		t.Fatalf("results = %v, want %v", kinds(got), want)
	}
}

func TestStepPassesTheErrorOfTheStore(t *testing.T) {
	boom := errors.New("boom")
	m, err := sessionmachine.New(&fakeStore{err: boom}, sessionmachine.Options{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	_, err = stepOf(t, m, session.PhaseRun, session.StateCreating).Apply(context.Background(), sessionRows(session.StateCreating, newSession()))
	if !errors.Is(err, boom) {
		t.Fatalf("error = %v, want %v", err, boom)
	}
}

func TestKernelStepIsDoneForAMovedKernelAndStaleForAnother(t *testing.T) {
	a, b := newKernel(), newKernel()
	m, err := sessionmachine.NewKernel(&fakeStore{kernels: session.KernelOutcome{Moved: []entity.KernelID{a}}})
	if err != nil {
		t.Fatalf("NewKernel: %v", err)
	}
	if m.Type() != kernelType() {
		t.Fatalf("Type = %s, want the kernel field type", m.Type())
	}
	var step reconcile.Step[session.KernelState, session.KernelDesired]
	for _, s := range m.Steps() {
		if s.Transition().Phase == session.PhaseKernelRun {
			step = s
		}
	}
	rows := []sessionmachine.KernelRow{
		{ID: entity.RuntimeID{Type: m.Type(), UUID: a.UUID()}, State: session.KernelCreating},
		{ID: entity.RuntimeID{Type: m.Type(), UUID: b.UUID()}, State: session.KernelCreating},
	}
	got, err := step.Apply(context.Background(), rows)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if want := []reconcile.ResultKind{reconcile.Done, reconcile.Stale}; !slices.Equal(kinds(got), want) {
		t.Fatalf("results = %v, want %v", kinds(got), want)
	}
}

func actionOf(t *testing.T, set sessionmachine.ActionSet, phase string, state session.State) reconcile.Action[session.State, session.DesiredState] {
	t.Helper()
	for _, a := range set.Sessions {
		if a.Phase() == phase && a.State() == state {
			return a
		}
	}
	t.Fatalf("no action %s in %s", phase, state)
	return nil
}

func TestCreateKernelsActionMapsTheAnswersToResults(t *testing.T) {
	ok, retry, rejected, none := newSession(), newSession(), newSession(), newSession()
	req := func(s entity.SessionID) session.KernelRequest {
		return session.KernelRequest{Name: uuid.Must(uuid.NewV7()).String(), Kernel: newKernel(), SessionID: s}
	}
	s := &fakeStore{
		requests: []session.KernelRequest{req(ok), req(retry), req(rejected)},
		answers:  session.ActionOutcome{Retry: []entity.SessionID{retry}, Applied: []entity.SessionID{rejected}},
	}
	set, err := sessionmachine.Actions(s, &fakeRuntime{})
	if err != nil {
		t.Fatalf("Actions: %v", err)
	}
	a := actionOf(t, set, session.PhaseCreateKernels, session.StateCreating)
	got, err := a.Apply(context.Background(), sessionRows(session.StateCreating, ok, retry, rejected, none))
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	want := []reconcile.ResultKind{reconcile.Done, reconcile.Retry, reconcile.Applied, reconcile.Stale}
	if !slices.Equal(kinds(got), want) {
		t.Fatalf("results = %v, want %v", kinds(got), want)
	}
	if len(s.recorded.List) != 3 || s.recorded.Phase != session.PhaseCreateKernels {
		t.Fatalf("recorded %+v, want 3 answers of create_kernels", s.recorded)
	}
}

func TestACallThatFailsIsRecordedAsAnError(t *testing.T) {
	id := newSession()
	s := &fakeStore{refs: []session.KernelRef{{Kernel: newKernel(), SessionID: id}}}
	set, err := sessionmachine.Actions(s, &fakeRuntime{err: errors.New("unreachable")})
	if err != nil {
		t.Fatalf("Actions: %v", err)
	}
	_, err = actionOf(t, set, session.PhaseTerminateKernels, session.StateTerminating).Apply(context.Background(), sessionRows(session.StateTerminating, id))
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if len(s.recorded.List) != 1 || s.recorded.List[0].Err != "unreachable" {
		t.Fatalf("recorded %+v, want one answer with the error", s.recorded.List)
	}
}

func TestObserveTurnsAMissingRunningKernelIntoTerminatedAndLeavesACreatingOne(t *testing.T) {
	for _, c := range []struct {
		state session.KernelState
		want  int
	}{{session.KernelRunning, 1}, {session.KernelTerminating, 1}, {session.KernelCreating, 0}} {
		k := newKernel()
		s := &fakeStore{changed: []entity.KernelID{k}, targets: []session.KernelTarget{{Name: k.String()}}}
		rt := &fakeRuntime{reports: []session.KernelReport{{Name: k.String(), State: session.ObservedAbsent, At: time.Now()}}}
		set, err := sessionmachine.Actions(s, rt)
		if err != nil {
			t.Fatalf("Actions: %v", err)
		}
		for _, a := range set.Kernels {
			if a.State() != c.state {
				continue
			}
			rows := []sessionmachine.KernelRow{{ID: entity.RuntimeID{Type: kernelType(), UUID: k.UUID()}, State: c.state}}
			got, err := a.Apply(context.Background(), rows)
			if err != nil {
				t.Fatalf("%s: Apply: %v", c.state, err)
			}
			if len(s.reports) != c.want {
				t.Fatalf("%s: recorded %d reports, want %d", c.state, len(s.reports), c.want)
			}
			if c.want == 1 && s.reports[0].State != session.ObservedTerminated {
				t.Fatalf("%s: recorded state %s, want terminated", c.state, s.reports[0].State)
			}
			if got[0].Kind != reconcile.Applied {
				t.Fatalf("%s: result %s, want applied (the store says the state changed)", c.state, got[0].Kind)
			}
		}
	}
}

// An absent report of a cache that is behind ends nothing: the runtime is read again.
func TestAnAbsentRunningKernelIsTerminatedOnlyWhenTheRuntimeConfirmsIt(t *testing.T) {
	for _, state := range []session.KernelState{session.KernelRunning, session.KernelTerminating} {
		for _, c := range []struct {
			name      string
			held, err bool
			recorded  int
		}{{name: "gone", recorded: 1}, {name: "still there", held: true}, {name: "read failed", err: true}} {
			k := newKernel()
			s := &fakeStore{targets: []session.KernelTarget{{Name: k.String()}}}
			rt := &fakeRuntime{reports: []session.KernelReport{{Name: k.String(), State: session.ObservedAbsent, At: time.Now()}}}
			if c.held {
				rt.held = []string{k.String()}
			}
			if c.err {
				rt.confirmErr = errors.New("the cluster does not answer")
			}
			set, err := sessionmachine.Actions(s, rt)
			if err != nil {
				t.Fatalf("Actions: %v", err)
			}
			rows := []sessionmachine.KernelRow{{ID: entity.RuntimeID{Type: kernelType(), UUID: k.UUID()}, State: state}}
			for _, a := range set.Kernels {
				if a.State() != state || a.Phase() != session.PhaseObserve {
					continue
				}
				got, err := a.Apply(context.Background(), rows)
				if err != nil {
					t.Fatalf("%s %s: Apply: %v", state, c.name, err)
				}
				if got[0].Kind != reconcile.Done && got[0].Kind != reconcile.Applied {
					t.Fatalf("%s %s: result %s", state, c.name, got[0].Kind)
				}
				if len(s.reports) != c.recorded {
					t.Fatalf("%s %s: recorded %+v, want %d reports", state, c.name, s.reports, c.recorded)
				}
			}
		}
	}
}

// A kernel that cannot be read is left as it is: the ones of its batch that ended are committed, with
// no error, which would say that nothing was.
func TestAKernelThatCannotBeReadIsDoneAndTheOthersOfItsBatchAreApplied(t *testing.T) {
	gone, unread := newKernel(), newKernel()
	s := &fakeStore{changed: []entity.KernelID{gone}, targets: []session.KernelTarget{{Name: gone.String()}, {Name: unread.String()}}}
	rt := &fakeRuntime{unread: []string{unread.String()}, reports: []session.KernelReport{
		{Name: gone.String(), State: session.ObservedAbsent, At: time.Now()},
		{Name: unread.String(), State: session.ObservedAbsent, At: time.Now()},
	}}
	set, err := sessionmachine.Actions(s, rt)
	if err != nil {
		t.Fatalf("Actions: %v", err)
	}
	rows := []sessionmachine.KernelRow{
		{ID: entity.RuntimeID{Type: kernelType(), UUID: gone.UUID()}, State: session.KernelRunning},
		{ID: entity.RuntimeID{Type: kernelType(), UUID: unread.UUID()}, State: session.KernelRunning},
	}
	for _, a := range set.Kernels {
		if a.State() != session.KernelRunning || a.Phase() != session.PhaseObserve {
			continue
		}
		got, err := a.Apply(context.Background(), rows)
		if err != nil {
			t.Fatalf("Apply: %v", err)
		}
		if got[0].Kind != reconcile.Applied || got[1].Kind != reconcile.Done {
			t.Fatalf("results = %v, want applied and done", got)
		}
		if len(s.reports) != 1 || s.reports[0].Name != gone.String() {
			t.Fatalf("recorded %+v, want the kernel that ended alone", s.reports)
		}
	}
}

func TestAKernelLeftOutOfTheObservationIsNeverRecordedAsTerminated(t *testing.T) {
	for _, state := range []session.KernelState{session.KernelRunning, session.KernelTerminating, session.KernelCreating} {
		k := newKernel()
		s := &fakeStore{}
		rt := &fakeRuntime{}
		set, err := sessionmachine.Actions(s, rt)
		if err != nil {
			t.Fatalf("Actions: %v", err)
		}
		for _, a := range set.Kernels {
			if a.State() != state {
				continue
			}
			got, err := a.Apply(context.Background(), []sessionmachine.KernelRow{{ID: entity.RuntimeID{Type: kernelType(), UUID: k.UUID()}, State: state}})
			if err != nil {
				t.Fatalf("%s: Apply: %v", state, err)
			}
			if len(s.reports) != 0 {
				t.Fatalf("%s: recorded %+v, want nothing for a kernel the runtime did not answer for", state, s.reports)
			}
			if got[0].Kind != reconcile.Done {
				t.Fatalf("%s: result %s, want done", state, got[0].Kind)
			}
		}
	}
}

// noLeases, noFailures and nowClock satisfy the worker's dependencies for a registration test.
type noLeases struct{}

func (noLeases) TryAcquire(context.Context, string, string, time.Duration) (worker.Lease, bool, error) {
	return worker.Lease{}, false, nil
}
func (noLeases) Renew(context.Context, worker.Lease, time.Duration) (bool, error) { return false, nil }
func (noLeases) Release(context.Context, worker.Lease) error                      { return nil }

type noFailures struct{}

func (noFailures) RecordFailures(context.Context, []worker.FailureRecord) error { return nil }

func TestTheMachinesRegisterWithTheirActions(t *testing.T) {
	w, err := reconcile.NewWorker(
		reconcile.Config{Holder: "h", LeaseTTL: time.Minute},
		reconcile.Deps{Leases: noLeases{}, Notifications: make(chan worker.Notification), Failures: noFailures{}, Clock: reconcile.SystemClock{}},
	)
	if err != nil {
		t.Fatalf("NewWorker: %v", err)
	}
	opts := reconcile.Options{Workers: 1, Batch: 10, Backoff: reconcile.Backoff{Base: time.Second, Max: time.Minute}, PollInterval: time.Second, PollSlack: time.Millisecond, ScanGap: time.Second}
	s := &fakeStore{}
	set, err := sessionmachine.Actions(s, &fakeRuntime{})
	if err != nil {
		t.Fatalf("Actions: %v", err)
	}
	ses, err := sessionmachine.New(s, sessionmachine.Options{}, set.Sessions...)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ker, err := sessionmachine.NewKernel(s, set.Kernels...)
	if err != nil {
		t.Fatalf("NewKernel: %v", err)
	}
	if err := reconcile.Register(w, ses, opts); err != nil {
		t.Fatalf("Register session: %v", err)
	}
	if err := reconcile.Register(w, ker, opts); err != nil {
		t.Fatalf("Register kernel: %v", err)
	}
}

func TestReleaseDeletesWhatAnEndedKernelLeftAndMarksItReleased(t *testing.T) {
	k := newKernel()
	s := &fakeStore{targets: []session.KernelTarget{{Name: k.String()}}}
	rt := &fakeRuntime{}
	set, err := sessionmachine.Actions(s, rt)
	if err != nil {
		t.Fatalf("Actions: %v", err)
	}
	var release reconcile.Action[session.KernelState, session.KernelDesired]
	for _, a := range set.Kernels {
		if a.Phase() == session.PhaseRelease {
			release = a
		}
	}
	if release == nil || release.State() != session.KernelTerminated {
		t.Fatalf("no release Action of the terminated state")
	}
	got, err := release.Apply(context.Background(), []sessionmachine.KernelRow{{ID: entity.RuntimeID{Type: kernelType(), UUID: k.UUID()}, State: session.KernelTerminated}})
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if rt.asked != 1 || len(s.released) != 1 || s.released[0] != k || got[0].Kind != reconcile.Done {
		t.Errorf("asked %d, released %v, result %v: want one request, the kernel released and done", rt.asked, s.released, got)
	}
}

func TestReleaseDoesNotMarkAKernelTheRuntimeFailedFor(t *testing.T) {
	k := newKernel()
	s := &fakeStore{targets: []session.KernelTarget{{Name: k.String()}}}
	rt := &fakeRuntime{err: errors.New("unreachable")}
	set, err := sessionmachine.Actions(s, rt)
	if err != nil {
		t.Fatalf("Actions: %v", err)
	}
	for _, a := range set.Kernels {
		if a.Phase() != session.PhaseRelease {
			continue
		}
		_, err := a.Apply(context.Background(), []sessionmachine.KernelRow{{ID: entity.RuntimeID{Type: kernelType(), UUID: k.UUID()}, State: session.KernelTerminated}})
		if err == nil || len(s.released) != 0 {
			t.Errorf("err %v, released %v: want the error and no kernel released", err, s.released)
		}
	}
}

// The release terminates every kernel and releases the run of a main kernel, which is marked
// released only when that succeeded.
func TestReleaseReleasesTheRunOfTheMainKernel(t *testing.T) {
	for name, releaseErr := range map[string]error{"released": nil, "the release of the run fails": errors.New("unreachable")} {
		t.Run(name, func(t *testing.T) {
			main, other := newKernel(), newKernel()
			run := &entity.SessionRun{MainKernel: main}
			s := &fakeStore{targets: []session.KernelTarget{{Name: main.String(), Run: run}, {Name: other.String()}}}
			rt := &fakeRuntime{releaseErr: releaseErr}
			set, err := sessionmachine.Actions(s, rt)
			if err != nil {
				t.Fatalf("Actions: %v", err)
			}
			rows := []sessionmachine.KernelRow{
				{ID: entity.RuntimeID{Type: kernelType(), UUID: main.UUID()}, State: session.KernelTerminated},
				{ID: entity.RuntimeID{Type: kernelType(), UUID: other.UUID()}, State: session.KernelTerminated},
			}
			for _, a := range set.Kernels {
				if a.Phase() != session.PhaseRelease {
					continue
				}
				_, err = a.Apply(context.Background(), rows)
			}
			want := []entity.KernelID{main, other}
			if releaseErr != nil {
				want = []entity.KernelID{other}
			}
			if (err == nil) != (releaseErr == nil) || !slices.Equal(s.released, want) {
				t.Errorf("err %v, released %v, want %v", err, s.released, want)
			}
			if rt.asked != 2 || len(rt.releases) != 1 || rt.releases[0].Run != run || !rt.releases[0].Ended {
				t.Errorf("terminated %d, releases %+v: want both kernels terminated and the run released once", rt.asked, rt.releases)
			}
		})
	}
}

// A kernel that was never placed on an agent is marked released with no request to the runtime.
func TestReleaseOfAKernelWithNoAgentAsksNothing(t *testing.T) {
	k := newKernel()
	s := &fakeStore{targets: []session.KernelTarget{{Name: k.String(), NoAgent: true}}}
	rt := &fakeRuntime{err: errors.New("unreachable")}
	set, err := sessionmachine.Actions(s, rt)
	if err != nil {
		t.Fatalf("Actions: %v", err)
	}
	for _, a := range set.Kernels {
		if a.Phase() != session.PhaseRelease {
			continue
		}
		got, err := a.Apply(context.Background(), []sessionmachine.KernelRow{{ID: entity.RuntimeID{Type: kernelType(), UUID: k.UUID()}, State: session.KernelTerminated}})
		if err != nil || rt.asked != 0 || len(s.released) != 1 || got[0].Kind != reconcile.Done {
			t.Errorf("err %v, asked %d, released %v, result %v: want no request, the kernel released and done", err, rt.asked, s.released, got)
		}
	}
}
