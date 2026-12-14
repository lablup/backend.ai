package reconcile

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/worker"
)

const (
	testPoll  = 5 * time.Second
	testGap   = time.Second
	testRetry = 2 * time.Second
	testBase  = 10 * time.Second
)

// fakeListener hands out a new channel on each Listen and sends it on listens.
type fakeListener struct {
	listens chan chan worker.Notification
}

func newFakeListener() *fakeListener {
	return &fakeListener{listens: make(chan chan worker.Notification, 8)}
}

func (f *fakeListener) Listen(context.Context) (<-chan worker.Notification, error) {
	ch := make(chan worker.Notification, 8)
	f.listens <- ch
	return ch, nil
}

// fakeFailures is a FailureStore that counts the attempts of a target as the failure row
// does and computes the next attempt time from the time of the last record.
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

func (f *fakeFailures) RecordFailure(_ context.Context, r worker.FailureRecord) error {
	f.store(r)
	f.recorded <- r
	return nil
}

func (f *fakeFailures) store(r worker.FailureRecord) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.records = append(f.records, r)
	f.attempts[r.Target]++
	f.at[r.Target] = f.clock.Now()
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

// fakeRec is a Machine over a set of rows with the Steps s→t and t→u toward x. A row in u
// is not a candidate. Candidates leaves out a target whose next attempt time has not come.
type fakeRec struct {
	clock    *fakeClock
	failures *fakeFailures
	// script holds the result of the n-th Apply call; the call moves the row on Done.
	script []Result
	// failScan makes the first Candidates call fail.
	failScan bool
	// holdFirst makes the first Apply call wait until a value arrives.
	holdFirst chan struct{}
	// stayFirst keeps the row in its state after the first Apply call.
	stayFirst bool
	// emptyFirst makes the first Current call wait until a value arrives and return no
	// request.
	emptyFirst chan struct{}

	calls chan string
	scans chan struct{}

	mu         sync.Mutex
	states     map[entity.RuntimeID]string
	reads      int
	scanned    int
	total      int
	running    int
	maxRunning int
}

func newFakeRec(c *fakeClock, r *fakeFailures, ids ...entity.RuntimeID) *fakeRec {
	f := &fakeRec{
		clock:    c,
		failures: r,
		calls:    make(chan string, 64),
		scans:    make(chan struct{}, 64),
		states:   make(map[entity.RuntimeID]string),
	}
	for _, id := range ids {
		f.add(id)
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

func (f *fakeRec) add(id entity.RuntimeID) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.states[id] = "s"
}

func (f *fakeRec) Candidates(_ context.Context, b Backoff, limit int) ([]entity.RuntimeID, error) {
	defer func() { f.scans <- struct{}{} }()
	f.mu.Lock()
	defer f.mu.Unlock()
	f.scanned++
	if f.failScan && f.scanned == 1 {
		return nil, ErrMachine
	}
	now := f.clock.Now()
	var ids []entity.RuntimeID
	for id, s := range f.states {
		if s != "u" && !f.failures.nextAttempt(id, b).After(now) && len(ids) < limit {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func (f *fakeRec) Current(_ context.Context, id entity.RuntimeID) (worker.Row[string, string], bool, error) {
	row, first := f.read(id)
	if first && f.emptyFirst != nil {
		<-f.emptyFirst
		row.Desired = ""
	}
	return row, row.State != "", nil
}

// read returns the row of id, with an empty state when there is none, and whether it is the
// first read.
func (f *fakeRec) read(id entity.RuntimeID) (worker.Row[string, string], bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads++
	return worker.Row[string, string]{ID: id, State: f.states[id], Desired: "x"}, f.reads == 1
}

// enter counts the call and returns its number.
func (f *fakeRec) enter() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.total++
	f.running++
	f.maxRunning = max(f.maxRunning, f.running)
	return f.total
}

func (f *fakeRec) leave(id entity.RuntimeID, to string, move bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.running--
	if move {
		f.states[id] = to
	}
}

func (f *fakeRec) stats() (total, maxRunning int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.total, f.maxRunning
}

// recStep is a Step of fakeRec. It returns the scripted result of the call and moves the
// row on Done.
type recStep struct {
	f *fakeRec
	t worker.Transition[string, string]
}

func (s recStep) Transition() worker.Transition[string, string] { return s.t }

func (s recStep) Apply(_ context.Context, row worker.Row[string, string]) (Result, error) {
	f := s.f
	n := f.enter()
	res := Result{Kind: Done}
	if n <= len(f.script) {
		res = f.script[n-1]
	}
	if n == 1 && f.holdFirst != nil {
		<-f.holdFirst
	}
	f.leave(row.ID, s.t.To, res.Kind == Done && (n != 1 || !f.stayFirst))
	f.calls <- s.t.Phase
	return res, nil
}

type loopFixture struct {
	clock    *fakeClock
	listener *fakeListener
	failures *fakeFailures
}

func newLoopFixture() *loopFixture {
	c := newFakeClock()
	return &loopFixture{clock: c, listener: newFakeListener(), failures: newFakeFailures(c)}
}

// start runs the machines of rec, as the lease job runs them, until the test ends.
func (f *loopFixture) start(t *testing.T, rec *fakeRec) {
	t.Helper()
	deps := Deps{Listener: f.listener, Failures: f.failures, Clock: f.clock}
	r, err := newMachineRunner[string, string](rec, testOptions())
	if err != nil {
		t.Fatalf("newMachineRunner: %v", err)
	}
	run := startRun(t, &machines{deps: deps, listenRetry: testRetry, all: []runner{r}})
	t.Cleanup(func() {
		if err := run.Stop(); err != nil {
			t.Errorf("machines = %v, want nil", err)
		}
	})
}

// afterWake lets the scan that a wake-up released run: the poll timer and then the gap
// timer of its wait are armed, and the gap passes.
func (f *loopFixture) afterWake(t *testing.T) {
	t.Helper()
	f.clock.awaitTimer(t)
	f.clock.awaitTimer(t)
	f.clock.Advance(testGap)
}

// afterPoll lets the next scan run by the poll: the poll timer is armed, the poll passes,
// then the gap timer is armed and the gap passes.
func (f *loopFixture) afterPoll(t *testing.T) {
	t.Helper()
	f.clock.awaitTimer(t)
	f.clock.Advance(testPoll)
	f.clock.awaitTimer(t)
	f.clock.Advance(testGap)
}

func TestMachinesRunTheNextStepWithoutWaitingForThePoll(t *testing.T) {
	f := newLoopFixture()
	rec := newFakeRec(f.clock, f.failures, thingID(1))
	f.start(t, rec)

	if p := recv(t, rec.calls); p != "first" {
		t.Fatalf("applied %s, want first", p)
	}
	f.afterWake(t)
	if p := recv(t, rec.calls); p != "second" {
		t.Fatalf("applied %s, want second", p)
	}
	f.afterWake(t)
	for range 3 {
		recv(t, rec.scans)
	}
	f.clock.awaitTimer(t)
	if total, _ := rec.stats(); total != 2 {
		t.Fatalf("applied %d Steps, want 2", total)
	}
}

func TestMachinesHandleATargetFoundDuringItsHandlingAgain(t *testing.T) {
	f := newLoopFixture()
	rec := newFakeRec(f.clock, f.failures, thingID(1))
	rec.holdFirst = make(chan struct{}, 1)
	rec.stayFirst = true
	f.start(t, rec)
	ch := recv(t, f.listener.listens)

	recv(t, rec.scans)
	ch <- worker.Notification{Type: thingType}
	f.afterWake(t)
	recv(t, rec.scans)
	f.clock.awaitTimer(t)
	rec.holdFirst <- struct{}{}
	if p := recv(t, rec.calls); p != "first" {
		t.Fatalf("applied %s, want first", p)
	}
	// The first run did not move the row; the scan woken after it handles the row again.
	f.clock.awaitTimer(t)
	f.clock.Advance(testGap)
	if p := recv(t, rec.calls); p != "first" {
		t.Fatalf("applied %s, want first again", p)
	}
	if total, maxRunning := rec.stats(); total != 2 || maxRunning != 1 {
		t.Fatalf("applied %d times with %d at once, want 2 times, 1 at once", total, maxRunning)
	}
}

func TestMachinesHandleATargetFoundDuringAHandlingWithoutAStep(t *testing.T) {
	f := newLoopFixture()
	rec := newFakeRec(f.clock, f.failures, thingID(1))
	rec.emptyFirst = make(chan struct{}, 1)
	f.start(t, rec)
	ch := recv(t, f.listener.listens)

	recv(t, rec.scans)
	ch <- worker.Notification{Type: thingType}
	f.afterWake(t)
	recv(t, rec.scans)
	f.clock.awaitTimer(t)
	rec.emptyFirst <- struct{}{}
	// The first handling found no request; the scan found the target during it, so the scan
	// is woken and the next handling applies the Step without waiting for the poll.
	f.clock.awaitTimer(t)
	f.clock.Advance(testGap)
	if p := recv(t, rec.calls); p != "first" {
		t.Fatalf("applied %s, want first", p)
	}
}

func TestMachinesRecordARetryAndWaitForTheBackoff(t *testing.T) {
	f := newLoopFixture()
	rec := newFakeRec(f.clock, f.failures, thingID(1))
	rec.script = []Result{{Kind: Retry, Failure: worker.Failure{Phase: "first", Code: "busy"}}}
	f.start(t, rec)

	recv(t, rec.calls)
	if r := recv(t, f.failures.recorded); r.Target != thingID(1) || r.Failure.Code != "busy" || r.Failure.State != "s" {
		t.Fatalf("recorded %+v, want busy in state s", r)
	}
	f.afterPoll(t) // at 6s: before the next attempt at 10s
	recv(t, rec.scans)
	recv(t, rec.scans)
	if total, _ := rec.stats(); total != 1 {
		t.Fatalf("applied %d times before the next attempt time, want 1", total)
	}
	f.afterPoll(t) // at 12s
	if p := recv(t, rec.calls); p != "first" {
		t.Fatalf("applied %s, want first", p)
	}
}

func TestMachinesKeepRunningAfterAFailedScanAndAPanickingStep(t *testing.T) {
	f := newLoopFixture()
	rec := newFakeRec(f.clock, f.failures, thingID(1))
	rec.failScan = true
	f.start(t, rec)
	panics := 0
	m := &fakeMachine{row: worker.Row[string, string]{ID: thingID(1), State: "s", Desired: "x"}}
	m.steps = []Step[string, string]{fakeStep{t: tr("first", "s", "x", "t"), panics: true, calls: &panics}}

	recv(t, rec.scans)
	f.afterPoll(t)
	if p := recv(t, rec.calls); p != "first" {
		t.Fatalf("applied %s after the failed scan, want first", p)
	}

	g := newLoopFixture()
	r, err := newMachineRunner[string, string](m, testOptions())
	if err != nil {
		t.Fatalf("newMachineRunner: %v", err)
	}
	run := startRun(t, &machines{deps: Deps{Listener: g.listener, Failures: g.failures, Clock: g.clock}, listenRetry: testRetry, all: []runner{r}})
	if r := recv(t, g.failures.recorded); !strings.Contains(r.Failure.Message, "step panicked") || r.Failure.State != "s" {
		t.Fatalf("recorded %+v, want the panic in state s", r)
	}
	g.afterPoll(t)
	if r := recv(t, g.failures.recorded); !strings.Contains(r.Failure.Message, "step panicked") {
		t.Fatalf("recorded %+v on the next scan, want the panic again", r)
	}
	if err := run.Stop(); err != nil {
		t.Fatalf("machines = %v, want nil", err)
	}
}

func TestMachinesListenAgainAndScanEveryType(t *testing.T) {
	f := newLoopFixture()
	rec := newFakeRec(f.clock, f.failures)
	f.start(t, rec)
	ch := recv(t, f.listener.listens)
	recv(t, rec.scans)

	rec.add(thingID(1))
	close(ch)
	f.clock.awaitTimer(t) // the poll of the scan
	f.clock.awaitTimer(t) // the retry of the listen
	f.clock.Advance(testRetry)
	recv(t, f.listener.listens)
	// The wake-up of listening again ends the wait whose poll timer is armed; the gap follows.
	f.clock.awaitTimer(t)
	f.clock.Advance(testGap)
	if p := recv(t, rec.calls); p != "first" {
		t.Fatalf("applied %s after listening again, want first", p)
	}
}

func TestDispatcherWakes(t *testing.T) {
	sessions := map[entity.Type]*typeSession{
		thingType: {wake: make(chan struct{}, 1)},
		"other":   {wake: make(chan struct{}, 1)},
	}
	d := dispatcher{sessions: sessions}
	woken := func() (n int) {
		for _, ts := range sessions {
			select {
			case <-ts.wake:
				n++
			default:
			}
		}
		return n
	}

	d.wake(worker.Notification{Type: thingType})
	if n := woken(); n != 1 || len(sessions[thingType].wake) != 0 {
		t.Fatalf("woke %d sessions for one type, want 1", n)
	}
	d.wake(worker.Notification{Type: "unknown"})
	if n := woken(); n != 0 {
		t.Fatalf("woke %d sessions for an unknown type, want 0", n)
	}
	d.wake(worker.Notification{Reconnected: true})
	if n := woken(); n != 2 {
		t.Fatalf("woke %d sessions on reconnect, want 2", n)
	}
}

func TestWorkerRunsTheMachinesWhileItHoldsTheLease(t *testing.T) {
	c := newFakeClock()
	leases := newScriptedLeases()
	failures := newFakeFailures(c)
	w, err := NewWorker(
		Config{Holder: "worker-1", LeaseTTL: leaseTTL, ListenRetry: testRetry},
		Deps{Leases: leases, Listener: newFakeListener(), Failures: failures, Clock: c},
	)
	if err != nil {
		t.Fatalf("NewWorker: %v", err)
	}
	rec := newFakeRec(c, failures, thingID(1))
	if err := Register[string, string](w, rec, testOptions()); err != nil {
		t.Fatalf("Register: %v", err)
	}
	run := startRun(t, w)

	if p := recv(t, rec.calls); p != "first" {
		t.Fatalf("applied %s, want first", p)
	}
	if err := run.Stop(); err != nil {
		t.Fatalf("run = %v, want nil", err)
	}
	if l := recv(t, leases.released); l.Name != GlobalLease || l.Term != 1 {
		t.Fatalf("released %+v, want term 1 of %s", l, GlobalLease)
	}
}
