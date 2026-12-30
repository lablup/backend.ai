package reconcile

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/worker"
)

const (
	testPoll = 5 * time.Second
	testGap  = time.Second
	testBase = 10 * time.Second
)

// fakeFailures holds the failure rows: those the loop records through FailureStore and those
// a Step writes with its transition (write). It counts the attempts of a target as the
// failure row does and computes the next attempt time from the time of the last row.
type fakeFailures struct {
	clock    *fakeClock
	mu       sync.Mutex
	records  []worker.FailureRecord
	attempts map[entity.RuntimeID]int
	at       map[entity.RuntimeID]time.Time
	recorded chan worker.FailureRecord
}

func newFakeFailures(c *fakeClock) *fakeFailures {
	return &fakeFailures{
		clock:    c,
		attempts: make(map[entity.RuntimeID]int),
		at:       make(map[entity.RuntimeID]time.Time),
		recorded: make(chan worker.FailureRecord, 64),
	}
}

func (f *fakeFailures) RecordFailures(_ context.Context, rs []worker.FailureRecord) error {
	for _, r := range rs {
		f.write(r, f.clock.Now())
		f.recorded <- r
	}
	return nil
}

// write writes the failure row of r at the time at, as the store operation of a Step does.
func (f *fakeFailures) write(r worker.FailureRecord, at time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.records = append(f.records, r)
	f.attempts[r.Target]++
	f.at[r.Target] = at
}

// nextAttempt is the time of the last record plus the backoff of its attempts.
func (f *fakeFailures) nextAttempt(id entity.RuntimeID, b Backoff) time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := f.attempts[id]
	if n == 0 {
		return time.Time{}
	}
	d := b.Base
	for i := 1; i < n && d < b.Max; i++ {
		d *= 2
	}
	return f.at[id].Add(min(d, b.Max))
}

// fakeRec is a Machine over a set of rows with the Steps s→t and t→u toward x. The
// candidates of a Step are the rows in its From whose next attempt time has come.
type fakeRec struct {
	clock    *fakeClock
	failures *fakeFailures
	// script holds the result kind of the n-th row applied; Done moves the row, Retry writes
	// a failure row with the code busy, as the store operation does.
	script []ResultKind
	// failScan makes the first Candidates call fail.
	failScan bool

	calls chan recCall
	// parts receives the row count of each Apply of the first Step.
	parts chan int

	mu      sync.Mutex
	states  map[entity.RuntimeID]string
	scanned int
	total   int
}

// recCall is one row a Step of fakeRec applied: its phase and the time.
type recCall struct {
	phase string
	at    time.Time
}

func newFakeRec(c *fakeClock, r *fakeFailures, ids ...entity.RuntimeID) *fakeRec {
	f := &fakeRec{
		clock:    c,
		failures: r,
		calls:    make(chan recCall, 64),
		parts:    make(chan int, 64),
		states:   make(map[entity.RuntimeID]string),
	}
	for _, id := range ids {
		f.states[id] = "s"
	}
	return f
}

func (f *fakeRec) Type() entity.Type { return thingType }

func (f *fakeRec) Steps() []Step[string, string] {
	return []Step[string, string]{
		recStep{f: f, t: tr("first", "s", "x", "t")},
		recStep{f: f, t: tr("second", "t", "x", "u")},
	}
}

func (f *fakeRec) candidates(from string, b Backoff, limit int) ([]entity.RuntimeID, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.scanned++
	if f.failScan && f.scanned == 1 {
		return nil, ErrMachine
	}
	now := f.clock.Now()
	var ids []entity.RuntimeID
	for id, s := range f.states {
		if s == from && !f.failures.nextAttempt(id, b).After(now) && len(ids) < limit {
			ids = append(ids, id)
		}
	}
	slices.SortFunc(ids, func(a, b entity.RuntimeID) int { return slices.Compare(a.UUID[:], b.UUID[:]) })
	return ids, nil
}

func (f *fakeRec) Current(_ context.Context, ids []entity.RuntimeID) ([]worker.Row[string, string], error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var rows []worker.Row[string, string]
	for _, id := range ids {
		if s := f.states[id]; s != "" {
			rows = append(rows, worker.Row[string, string]{ID: id, State: s, Desired: "x"})
		}
	}
	return rows, nil
}

// next counts the call and returns its scripted kind.
func (f *fakeRec) next() ResultKind {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.total++
	if f.total <= len(f.script) {
		return f.script[f.total-1]
	}
	return Done
}

func (f *fakeRec) move(id entity.RuntimeID, to string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.states[id] = to
}

// recStep is a Step of fakeRec. It applies each row: it returns the scripted result kind,
// moves the row on Done and writes a failure row on Retry.
type recStep struct {
	f *fakeRec
	t worker.Transition[string, string]
}

func (s recStep) Transition() worker.Transition[string, string] { return s.t }

func (s recStep) Candidates(_ context.Context, b Backoff, limit int) ([]entity.RuntimeID, error) {
	return s.f.candidates(s.t.From, b, limit)
}

func (s recStep) Apply(_ context.Context, rows []worker.Row[string, string]) ([]Result, error) {
	f := s.f
	if s.t.Phase == "first" {
		f.parts <- len(rows)
	}
	results := make([]Result, 0, len(rows))
	for _, row := range rows {
		kind := f.next()
		at := f.clock.Now()
		if kind == Retry {
			f.failures.write(worker.FailureRecord{
				Target:  row.ID,
				Failure: worker.Failure{State: row.State, Phase: s.t.Phase, Code: "busy"},
			}, at)
		}
		// The call is sent before the row moves, so it comes before a call of the next Step.
		f.calls <- recCall{phase: s.t.Phase, at: at}
		if kind == Done {
			f.move(row.ID, s.t.To)
		}
		results = append(results, Result{Kind: kind})
	}
	return results, nil
}

// startJob runs the Steps of m as the lease job of its type runs them, with the dispatcher
// of notes, until the test ends.
func startJob(t *testing.T, m Machine[string, string], deps Deps) {
	t.Helper()
	startJobWith(t, m, testOptions(), deps)
}

// startJobWith is startJob with opts.
func startJobWith(t *testing.T, m Machine[string, string], opts Options, deps Deps) {
	t.Helper()
	runners, err := newStepRunners(m, opts)
	if err != nil {
		t.Fatalf("newStepRunners: %v", err)
	}
	ts := &typeSessions{}
	for _, r := range runners {
		ts.all = append(ts.all, newStepSession(r, ts, deps))
	}
	job := startRun(t, typeJob{t: m.Type(), sessions: ts})
	disp := startRun(t, dispatcher{notes: deps.Notifications, sessions: map[entity.Type]*typeSessions{m.Type(): ts}})
	t.Cleanup(func() {
		if err := job.Stop(); err != nil {
			t.Errorf("job = %v, want nil", err)
		}
		if err := disp.Stop(); err != nil {
			t.Errorf("dispatcher = %v, want nil", err)
		}
	})
}

func loopDeps(c *fakeClock, failures FailureStore) Deps {
	return Deps{Notifications: make(chan worker.Notification), Failures: failures, Clock: c}
}

func TestMachinesRunEachStepInTurn(t *testing.T) {
	c := newFakeClock()
	failures := newFakeFailures(c)
	rec := newFakeRec(c, failures, thingID(1))
	startJob(t, rec, loopDeps(c, failures))

	if p := drive(t, c, rec.calls).phase; p != "first" {
		t.Fatalf("applied %s, want first", p)
	}
	if p := drive(t, c, rec.calls).phase; p != "second" {
		t.Fatalf("applied %s, want second", p)
	}
}

func TestMachinesWaitForTheBackoffOfARetry(t *testing.T) {
	c := newFakeClock()
	failures := newFakeFailures(c)
	rec := newFakeRec(c, failures, thingID(1))
	rec.script = []ResultKind{Retry}
	startJob(t, rec, loopDeps(c, failures))

	first := drive(t, c, rec.calls)
	again := drive(t, c, rec.calls)
	if again.phase != "first" || again.at.Sub(first.at) < testBase {
		t.Fatalf("applied %s %s after the Retry, want first after the backoff %s", again.phase, again.at.Sub(first.at), testBase)
	}
	// The Step wrote the failure row; the loop records none.
	select {
	case r := <-failures.recorded:
		t.Fatalf("the loop recorded %+v for a Retry", r)
	default:
	}
}

func TestMachinesTryAWaitAgainWithoutAFailure(t *testing.T) {
	c := newFakeClock()
	failures := newFakeFailures(c)
	rec := newFakeRec(c, failures, thingID(1))
	rec.script = []ResultKind{Wait}
	startJob(t, rec, loopDeps(c, failures))

	drive(t, c, rec.calls)
	if p := drive(t, c, rec.calls).phase; p != "first" {
		t.Fatalf("applied %s after the Wait, want first again", p)
	}
	if next := failures.nextAttempt(thingID(1), testOptions().Backoff); !next.IsZero() {
		t.Fatalf("next attempt %v, want no failure row for a Wait", next)
	}
}

func TestMachinesApplyTheCandidatesInPartsOfTheWorkRoutines(t *testing.T) {
	c := newFakeClock()
	failures := newFakeFailures(c)
	rec := newFakeRec(c, failures, thingID(1), thingID(2), thingID(3))
	startJob(t, rec, loopDeps(c, failures))

	// testOptions has two work routines: three candidates of the first Step are two parts
	// of two and one rows.
	got := []int{recv(t, rec.parts), recv(t, rec.parts)}
	slices.Sort(got)
	if !slices.Equal(got, []int{1, 2}) {
		t.Fatalf("parts = %v, want one part of 2 rows and one of 1", got)
	}
}

// orderedRec is fakeRec whose first Step is Ordered.
type orderedRec struct{ *fakeRec }

func (o orderedRec) Steps() []Step[string, string] {
	first := tr("first", "s", "x", "t")
	first.Ordered = true
	return []Step[string, string]{recStep{f: o.fakeRec, t: first}}
}

func TestMachinesApplyTheCandidatesOfAnOrderedStepAsOnePart(t *testing.T) {
	c := newFakeClock()
	failures := newFakeFailures(c)
	rec := newFakeRec(c, failures, thingID(1), thingID(2), thingID(3))
	startJob(t, orderedRec{rec}, loopDeps(c, failures))

	// testOptions has two work routines; an ordered Step has one.
	if got := recv(t, rec.parts); got != 3 {
		t.Fatalf("part = %d rows, want the 3 candidates", got)
	}
}

// queueStep is an ordered Step whose rows all wait. Its first Apply holds until release is
// closed.
type queueStep struct {
	mu      sync.Mutex
	queued  []entity.RuntimeID
	applied [][]entity.RuntimeID
	release chan struct{}
}

func (q *queueStep) Type() entity.Type { return thingType }

func (q *queueStep) Steps() []Step[string, string] { return []Step[string, string]{q} }

func (q *queueStep) Transition() worker.Transition[string, string] {
	t := tr("go", "s", "x", "t")
	t.Ordered = true
	return t
}

func (q *queueStep) Candidates(context.Context, Backoff, int) ([]entity.RuntimeID, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	return slices.Clone(q.queued), nil
}

func (q *queueStep) Current(_ context.Context, ids []entity.RuntimeID) ([]worker.Row[string, string], error) {
	rows := make([]worker.Row[string, string], 0, len(ids))
	for _, id := range ids {
		rows = append(rows, worker.Row[string, string]{ID: id, State: "s", Desired: "x"})
	}
	return rows, nil
}

func (q *queueStep) Apply(_ context.Context, rows []worker.Row[string, string]) ([]Result, error) {
	ids := make([]entity.RuntimeID, 0, len(rows))
	results := make([]Result, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
		results = append(results, Result{Kind: Wait})
	}
	if q.record(ids) == 1 {
		<-q.release
	}
	return results, nil
}

func (q *queueStep) record(ids []entity.RuntimeID) int {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.applied = append(q.applied, ids)
	return len(q.applied)
}

func (q *queueStep) queue(ids ...entity.RuntimeID) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.queued = ids
}

func (q *queueStep) calls() [][]entity.RuntimeID {
	q.mu.Lock()
	defer q.mu.Unlock()
	return slices.Clone(q.applied)
}

// A target that arrives while an ordered Step applies is not applied ahead of the targets of
// that batch: the next batch holds both in the order of Candidates.
func TestAnOrderedStepScansAfterTheHandlingOfTheLastScan(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newFakeClock()
		notes := make(chan worker.Notification)
		q := &queueStep{release: make(chan struct{})}
		q.queue(thingID(1), thingID(2))
		startJob(t, q, Deps{Notifications: notes, Failures: newFakeFailures(c), Clock: c})
		synctest.Wait()

		q.queue(thingID(3), thingID(1), thingID(2))
		notes <- worker.Notification{Type: thingType}
		synctest.Wait()
		c.Advance(testGap)
		synctest.Wait()
		if got := q.calls(); len(got) != 1 {
			t.Fatalf("applied = %v during the first batch, want it alone", got)
		}

		close(q.release)
		synctest.Wait()
		c.Advance(testGap)
		synctest.Wait()
		want := [][]entity.RuntimeID{{thingID(1), thingID(2)}, {thingID(3), thingID(1), thingID(2)}}
		if got := q.calls(); !slices.EqualFunc(got, want, slices.Equal) {
			t.Fatalf("applied = %v, want %v", got, want)
		}
	})
}

func TestMachinesKeepRunningAfterAFailedScanAndAPanickingStep(t *testing.T) {
	c := newFakeClock()
	failures := newFakeFailures(c)
	rec := newFakeRec(c, failures, thingID(1))
	rec.failScan = true
	startJob(t, rec, loopDeps(c, failures))
	if p := drive(t, c, rec.calls).phase; p != "first" {
		t.Fatalf("applied %s after the failed scan, want first", p)
	}

	g := newFakeClock()
	gf := newFakeFailures(g)
	var panics [][]entity.RuntimeID
	m := &fakeMachine{rows: []worker.Row[string, string]{row(1, "s", "x")}}
	m.steps = []Step[string, string]{fakeStep{t: tr("first", "s", "x", "t"), cands: m.ids(), panics: true, calls: &panics}}
	startJob(t, m, loopDeps(g, gf))
	if r := recv(t, gf.recorded); !strings.Contains(r.Failure.Message, "step panicked") || r.Failure.State != "s" {
		t.Fatalf("recorded %+v, want the panic in state s", r)
	}
	if r := drive(t, g, gf.recorded); !strings.Contains(r.Failure.Message, "step panicked") {
		t.Fatalf("recorded %+v on the next scan, want the panic again", r)
	}
}

func TestMachinesScanOnThePollAfterTheNotificationsClose(t *testing.T) {
	c := newFakeClock()
	failures := newFakeFailures(c)
	rec := newFakeRec(c, failures, thingID(1))
	notes := make(chan worker.Notification)
	close(notes)
	startJob(t, rec, Deps{Notifications: notes, Failures: failures, Clock: c})

	if p := drive(t, c, rec.calls).phase; p != "first" {
		t.Fatalf("applied %s, want first", p)
	}
}

// fakeRunner is a runner whose step moves the ids it is given when moves is set.
type fakeRunner struct {
	moves bool
}

func (fakeRunner) entityType() entity.Type { return thingType }
func (fakeRunner) phase() string           { return "go" }
func (fakeRunner) options() Options        { return testOptions() }
func (fakeRunner) isAction() bool          { return false }
func (fakeRunner) ordered() bool           { return false }

func (fakeRunner) candidates(context.Context, []entity.RuntimeID, int) ([]entity.RuntimeID, error) {
	return nil, nil
}

func (r fakeRunner) step(_ context.Context, ids []entity.RuntimeID) (stepResult, error) {
	if r.moves {
		return stepResult{moved: ids}, nil
	}
	return stepResult{}, nil
}

// woken reports whether s has a pending wake-up and takes it.
func woken(s *stepSession) bool {
	select {
	case <-s.wake:
		return true
	default:
		return false
	}
}

func TestHandleWakesEveryStepOfTheTypeWhenARowMoves(t *testing.T) {
	ts := &typeSessions{}
	deps := loopDeps(newFakeClock(), newFakeFailures(newFakeClock()))
	moving := newStepSession(fakeRunner{moves: true}, ts, deps)
	other := newStepSession(fakeRunner{}, ts, deps)
	ts.all = []*stepSession{moving, other}

	moving.claim(thingID(1))
	moving.handle(t.Context(), []entity.RuntimeID{thingID(1)})
	if !woken(moving) || !woken(other) {
		t.Fatal("a moved row did not wake every Step of the type")
	}
	other.claim(thingID(2))
	other.handle(t.Context(), []entity.RuntimeID{thingID(2)})
	if woken(moving) || woken(other) {
		t.Fatal("a handling that moved nothing woke a Step")
	}
}

func TestHandleWakesItsStepWhenAScanFoundATargetDuringTheHandling(t *testing.T) {
	ts := &typeSessions{}
	deps := loopDeps(newFakeClock(), newFakeFailures(newFakeClock()))
	s := newStepSession(fakeRunner{}, ts, deps)
	other := newStepSession(fakeRunner{}, ts, deps)
	ts.all = []*stepSession{s, other}

	if !s.claim(thingID(1)) {
		t.Fatal("claim = false for a free target")
	}
	if s.claim(thingID(1)) {
		t.Fatal("claim = true for a target being handled")
	}
	s.handle(t.Context(), []entity.RuntimeID{thingID(1)})
	if !woken(s) || woken(other) {
		t.Fatal("want only the Step that found the target during the handling woken")
	}
	if !s.claim(thingID(1)) {
		t.Fatal("claim = false after the handling ended")
	}
}

func TestDispatcherWakes(t *testing.T) {
	deps := loopDeps(newFakeClock(), newFakeFailures(newFakeClock()))
	things, others := &typeSessions{}, &typeSessions{}
	things.all = []*stepSession{newStepSession(fakeRunner{}, things, deps), newStepSession(fakeRunner{}, things, deps)}
	others.all = []*stepSession{newStepSession(fakeRunner{}, others, deps)}
	d := dispatcher{sessions: map[entity.Type]*typeSessions{thingType: things, "other": others}}
	count := func() (n int) {
		for _, ts := range []*typeSessions{things, others} {
			for _, s := range ts.all {
				if woken(s) {
					n++
				}
			}
		}
		return n
	}

	d.wake(worker.Notification{Type: thingType})
	if n := count(); n != 2 {
		t.Fatalf("woke %d Steps for one type of two Steps, want 2", n)
	}
	d.wake(worker.Notification{Type: "unknown"})
	if n := count(); n != 0 {
		t.Fatalf("woke %d Steps for an unknown type, want 0", n)
	}
	d.wake(worker.Notification{Connected: true})
	if n := count(); n != 3 {
		t.Fatalf("woke %d Steps on connect, want 3", n)
	}
}

// otherRec is fakeRec under another entity type.
type otherRec struct{ *fakeRec }

func (otherRec) Type() entity.Type { return "other" }

func TestWorkerRunsEachTypeUnderTheLeaseOfTheType(t *testing.T) {
	c := newFakeClock()
	leases := newScriptedLeases()
	failures := newFakeFailures(c)
	w, err := NewWorker(
		Config{Holder: "worker-1", LeaseTTL: leaseTTL},
		Deps{Leases: leases, Notifications: make(chan worker.Notification), Failures: failures, Clock: c},
	)
	if err != nil {
		t.Fatalf("NewWorker: %v", err)
	}
	rec := newFakeRec(c, failures, thingID(1))
	other := newFakeRec(c, failures, thingID(2))
	for _, m := range []Machine[string, string]{rec, otherRec{other}} {
		if err := Register(w, m, testOptions()); err != nil {
			t.Fatalf("Register: %v", err)
		}
	}
	run := startRun(t, w)

	if p := recv(t, rec.calls).phase; p != "first" {
		t.Fatalf("applied %s, want first", p)
	}
	if p := recv(t, other.calls).phase; p != "first" {
		t.Fatalf("applied %s of the other type, want first", p)
	}
	if n := w.slots.Load(); n != 2 {
		t.Fatalf("slots = %d with the leases of two types, want 2 shared by them", n)
	}
	if err := run.Stop(); err != nil {
		t.Fatalf("run = %v, want nil", err)
	}
	names := []string{recv(t, leases.released).Name, recv(t, leases.released).Name}
	slices.Sort(names)
	if !slices.Equal(names, []string{"other", "thing"}) {
		t.Fatalf("released %v, want the leases of both types", names)
	}
}

// brokenFailures is a FailureStore that sends each call on calls, then fails or panics.
type brokenFailures struct {
	panics bool
	calls  chan struct{}
}

func (b brokenFailures) RecordFailures(context.Context, []worker.FailureRecord) error {
	b.calls <- struct{}{}
	if b.panics {
		panic("record panicked")
	}
	return ErrMachine
}

func TestMachinesKeepRunningAfterRecordFailuresFails(t *testing.T) {
	for name, panics := range map[string]bool{"error": false, "panic": true} {
		t.Run(name, func(t *testing.T) {
			c := newFakeClock()
			failures := brokenFailures{panics: panics, calls: make(chan struct{}, 64)}
			var calls [][]entity.RuntimeID
			m := &fakeMachine{rows: []worker.Row[string, string]{row(1, "s", "x")}}
			m.steps = []Step[string, string]{fakeStep{t: tr("first", "s", "x", "t"), cands: m.ids(), fail: true, calls: &calls}}
			startJob(t, m, loopDeps(c, failures))
			recv(t, failures.calls)
			// The next scan applies the Step again and records again.
			drive(t, c, failures.calls)
		})
	}
}

func TestSplitGivesPartsThatDifferByAtMostOne(t *testing.T) {
	ids := func(n int) []entity.RuntimeID {
		out := make([]entity.RuntimeID, n)
		for i := range out {
			out[i] = thingID(byte(i))
		}
		return out
	}
	cases := []struct {
		ids, n int
		sizes  []int
	}{
		{ids: 10, n: 4, sizes: []int{3, 3, 2, 2}},
		{ids: 9, n: 8, sizes: []int{2, 1, 1, 1, 1, 1, 1, 1}},
		{ids: 2, n: 4, sizes: []int{1, 1}},
		{ids: 0, n: 2, sizes: []int{}},
	}
	for _, tc := range cases {
		parts := split(ids(tc.ids), tc.n)
		sizes := []int{}
		var joined []entity.RuntimeID
		for _, p := range parts {
			sizes = append(sizes, len(p))
			joined = append(joined, p...)
		}
		if !slices.Equal(sizes, tc.sizes) || !slices.Equal(joined, ids(tc.ids)[:len(joined)]) || len(joined) != tc.ids {
			t.Errorf("split(%d, %d) sizes = %v, want %v in order", tc.ids, tc.n, sizes, tc.sizes)
		}
	}
}

func TestANewRunOfTheJobHandlesATargetALeftClaimHeld(t *testing.T) {
	c := newFakeClock()
	failures := newFakeFailures(c)
	rec := newFakeRec(c, failures, thingID(1))
	runners, err := newStepRunners[string, string](rec, testOptions())
	if err != nil {
		t.Fatalf("newStepRunners: %v", err)
	}
	ts := &typeSessions{}
	for _, r := range runners {
		ts.all = append(ts.all, newStepSession(r, ts, loopDeps(c, failures)))
	}
	// A run that stopped while it handed out the target left its claim.
	ts.all[0].claim(thingID(1))
	job := startRun(t, typeJob{t: thingType, sessions: ts})
	if p := drive(t, c, rec.calls).phase; p != "first" {
		t.Fatalf("applied %s, want first in the new run", p)
	}
	if err := job.Stop(); err != nil {
		t.Fatalf("job = %v, want nil", err)
	}
}

// countWaker sends on woken for each Wake.
type countWaker struct{ woken chan struct{} }

func (c countWaker) Wake() { c.woken <- struct{}{} }

// A notification of the type of a Waker, and a Connected one, wake it; another type does not.
func TestTheDispatcherWakesTheWakersOfTheNotifiedType(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		notes := make(chan worker.Notification)
		k := countWaker{woken: make(chan struct{}, 8)}
		disp := startRun(t, dispatcher{notes: notes, wakers: map[entity.Type][]Waker{thingType: {k}}})
		for _, n := range []struct {
			note worker.Notification
			want int
		}{
			{note: worker.Notification{Type: "other"}},
			{note: worker.Notification{Type: thingType}, want: 1},
			{note: worker.Notification{Connected: true}, want: 1},
		} {
			notes <- n.note
			synctest.Wait()
			if got := len(k.woken); got != n.want {
				t.Errorf("%+v woke %d times, want %d", n.note, got, n.want)
			}
			for len(k.woken) > 0 {
				<-k.woken
			}
		}
		if err := disp.Stop(); err != nil {
			t.Errorf("dispatcher = %v, want nil", err)
		}
	})
}
