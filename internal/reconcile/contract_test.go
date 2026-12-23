package reconcile

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/worker"
)

func pair(calls *[][]entity.RuntimeID) []Step[string, string] {
	return []Step[string, string]{
		fakeStep{t: tr("early", "s", "x", "t"), kind: Done, calls: calls},
		fakeStep{t: tr("late", "s", "x", "u"), kind: Done, calls: calls},
	}
}

func TestRegisterStepsOfOneStateByPhase(t *testing.T) {
	var calls [][]entity.RuntimeID
	t.Run("another phase registers", func(t *testing.T) {
		m := &fakeMachine{steps: pair(&calls)}
		if _, err := newStepRunners[string, string](m, testOptions()); err != nil {
			t.Fatalf("newStepRunners = %v, want nil", err)
		}
	})
	t.Run("the same phase and desired is an error", func(t *testing.T) {
		m := &fakeMachine{steps: []Step[string, string]{
			fakeStep{t: tr("go", "s", "x", "t"), calls: &calls},
			fakeStep{t: tr("go", "s", "x", "u"), calls: &calls},
		}}
		if _, err := newStepRunners[string, string](m, testOptions()); err == nil || !strings.Contains(err.Error(), "duplicate step") {
			t.Fatalf("newStepRunners = %v, want a duplicate step error", err)
		}
	})
	t.Run("the same phase of another desired registers", func(t *testing.T) {
		m := &fakeMachine{steps: []Step[string, string]{
			fakeStep{t: tr("go", "s", "x", "t"), calls: &calls},
			fakeStep{t: tr("go", "s", "y", "t"), calls: &calls},
		}}
		if _, err := newStepRunners[string, string](m, testOptions()); err != nil {
			t.Fatalf("newStepRunners = %v, want nil", err)
		}
	})
}

// condSteps is the Steps of two conditions on one (s, x) over a shared table of conditions,
// as the store operations of two Steps are over one table. Apply checks the condition again,
// as the store operation does in the transaction, and a row that no longer meets it is Stale.
type condTable struct {
	mu    sync.Mutex
	cond  map[entity.RuntimeID]string
	calls chan recCall
	clock *fakeClock
	fails *phaseFailures
	// afterRead runs after Current reads the rows, so a test changes a condition between the
	// lookup and the apply.
	afterRead func()
}

func newCondTable(c *fakeClock, ids ...entity.RuntimeID) *condTable {
	t := &condTable{cond: map[entity.RuntimeID]string{}, calls: make(chan recCall, 64), clock: c, fails: newPhaseFailures(c)}
	for _, id := range ids {
		t.cond[id] = ""
	}
	return t
}

func (c *condTable) set(id entity.RuntimeID, cond string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cond[id] = cond
}

func (c *condTable) Type() entity.Type { return thingType }

func (c *condTable) Current(_ context.Context, ids []entity.RuntimeID) ([]worker.Row[string, string], error) {
	var out []worker.Row[string, string]
	for _, id := range ids {
		out = append(out, worker.Row[string, string]{ID: id, State: "s", Desired: "x"})
	}
	if c.afterRead != nil {
		c.afterRead()
	}
	return out, nil
}

func (c *condTable) Steps() []Step[string, string] {
	return []Step[string, string]{condStep{c: c, phase: "a"}, condStep{c: c, phase: "b"}}
}

// condStep applies to the rows whose condition is its phase and returns kind.
type condStep struct {
	c     *condTable
	phase string
	kind  ResultKind
}

func (s condStep) Transition() worker.Transition[string, string] {
	return tr(s.phase, "s", "x", "t")
}

func (s condStep) Candidates(_ context.Context, b Backoff, limit int) ([]entity.RuntimeID, error) {
	s.c.mu.Lock()
	defer s.c.mu.Unlock()
	var ids []entity.RuntimeID
	for id, cond := range s.c.cond {
		if cond == s.phase && !s.c.fails.next(id, s.phase, b).After(s.c.clock.Now()) && len(ids) < limit {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func (s condStep) Apply(_ context.Context, rows []worker.Row[string, string]) ([]Result, error) {
	s.c.mu.Lock()
	defer s.c.mu.Unlock()
	out := make([]Result, len(rows))
	for i, r := range rows {
		if s.c.cond[r.ID] != s.phase {
			out[i] = Result{Kind: Stale}
			continue
		}
		s.c.calls <- recCall{phase: s.phase, at: s.c.clock.Now()}
		out[i] = Result{Kind: Retry}
		if s.kind != "" {
			out[i] = Result{Kind: s.kind}
		}
		if out[i].Kind == Retry {
			s.c.fails.write(r.ID, s.phase)
		}
	}
	return out, nil
}

// phaseFailures holds the failure rows as the history keeps them: the attempts and the time
// of the last row of each (target, phase), so a failure of another phase does not touch them.
type phaseFailures struct {
	clock    *fakeClock
	mu       sync.Mutex
	attempts map[phaseKey]int
	at       map[phaseKey]time.Time
}

type phaseKey struct {
	id    entity.RuntimeID
	phase string
}

func newPhaseFailures(c *fakeClock) *phaseFailures {
	return &phaseFailures{clock: c, attempts: map[phaseKey]int{}, at: map[phaseKey]time.Time{}}
}

func (f *phaseFailures) write(id entity.RuntimeID, phase string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := phaseKey{id, phase}
	f.attempts[k]++
	f.at[k] = f.clock.Now()
}

func (f *phaseFailures) next(id entity.RuntimeID, phase string, b Backoff) time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := phaseKey{id, phase}
	n := f.attempts[k]
	if n == 0 {
		return time.Time{}
	}
	d := b.Base
	for i := 1; i < n && d < b.Max; i++ {
		d *= 2
	}
	return f.at[k].Add(min(d, b.Max))
}

// driveBy moves the clock by step at each tick of a millisecond until ch has a value. The
// loops arm a timer only when one fires, so the clock moves on its own, not on an arm as
// drive does, and a small step keeps the time a loop moves short against the intervals the
// test checks.
func driveBy[T any](t *testing.T, c *fakeClock, ch <-chan T, step time.Duration) T {
	t.Helper()
	limit := time.After(waitLimit)
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case v := <-ch:
			return v
		case <-c.armed:
		case <-tick.C:
			c.Advance(step)
		case <-limit:
			t.Fatal("timed out driving the clock to an event")
			panic("unreachable")
		}
	}
}

// A row that failed in one Step meets the condition of another Step: the other Step does not
// wait for the interval of the first, and the interval of each grows by its own failures
// whatever the other Step did between them.
func TestAnotherStepDoesNotWaitForTheIntervalOfAFailedStep(t *testing.T) {
	c := newFakeClock()
	id := thingID(1)
	table := newCondTable(c, id)
	table.set(id, "a")
	startJob(t, table, loopDeps(c, newFakeFailures(c)))

	a1 := driveBy(t, c, table.calls, 50*time.Millisecond)
	table.set(id, "b")
	b1 := driveBy(t, c, table.calls, 50*time.Millisecond)
	if a1.phase != "a" || b1.phase != "b" || b1.at.Sub(a1.at) >= testBase {
		t.Fatalf("calls %+v then %+v; want b before the interval %s of the failed a", a1, b1, testBase)
	}
	table.set(id, "a")
	a2 := driveBy(t, c, table.calls, 50*time.Millisecond)
	if a2.phase != "a" || a2.at.Sub(a1.at) < testBase {
		t.Fatalf("second a = %+v, want it after the interval %s of its first failure", a2, testBase)
	}
	// The failure of b between the two failures of a did not reset the attempts of a.
	a3 := driveBy(t, c, table.calls, 50*time.Millisecond)
	if a3.phase != "a" || a3.at.Sub(a2.at) < 2*testBase {
		t.Fatalf("third a = %+v after %s, want the interval %s of two failures", a3, a3.at.Sub(a2.at), 2*testBase)
	}
}

// A row that comes to meet the condition of another Step after the lookup is Stale for the
// Step that read it, so the Step does not apply to it.
func TestARowThatChangesAfterTheLookupIsStale(t *testing.T) {
	c := newFakeClock()
	first, second := thingID(1), thingID(2)
	table := newCondTable(c, first, second)
	table.set(first, "b")
	table.set(second, "b")
	table.afterRead = func() { table.set(first, "a") }
	rs, err := newStepRunners[string, string](table, testOptions())
	if err != nil {
		t.Fatal(err)
	}
	res, err := rs[1].step(t.Context(), []entity.RuntimeID{first, second})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.moved) != 0 || len(res.failures) != 0 || len(table.calls) != 1 {
		t.Fatalf("step = %+v, calls %d; want only the second row applied, as a Retry", res, len(table.calls))
	}
	if got := recv(t, table.calls); got.phase != "b" {
		t.Fatalf("call = %+v, want the b Step", got)
	}
	table.mu.Lock()
	defer table.mu.Unlock()
	if table.fails.attempts[phaseKey{first, "b"}] != 0 || table.fails.attempts[phaseKey{second, "b"}] != 1 {
		t.Fatalf("failures = %v, want one on the second row and none on the first", table.fails.attempts)
	}
}

// actionMachine is a Machine with a Step from s and an Action in s.
type actionMachine struct {
	*fakeMachine
	action Action[string, string]
}

func (m actionMachine) Actions() []Action[string, string] { return []Action[string, string]{m.action} }

type fakeAction struct {
	phase string
	kind  ResultKind
	fail  bool
	calls *[][]entity.RuntimeID
}

func (a fakeAction) Phase() string { return a.phase }
func (a fakeAction) State() string { return "s" }
func (a fakeAction) Candidates(context.Context, Backoff, []entity.RuntimeID, int) ([]entity.RuntimeID, error) {
	return []entity.RuntimeID{thingID(1)}, nil
}

func (a fakeAction) Apply(_ context.Context, rows []worker.Row[string, string]) ([]Result, error) {
	ids := make([]entity.RuntimeID, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	*a.calls = append(*a.calls, ids)
	if a.fail {
		return nil, ErrMachine
	}
	out := make([]Result, len(rows))
	for i := range out {
		out[i] = Result{Kind: a.kind}
	}
	return out, nil
}

func newActionMachine(a fakeAction, desired string) (actionMachine, *[][]entity.RuntimeID) {
	calls := a.calls
	step := fakeStep{t: tr("go", "s", "x", "t"), kind: Done, calls: calls}
	m := &fakeMachine{rows: []worker.Row[string, string]{row(1, "s", desired)}, steps: []Step[string, string]{step}}
	return actionMachine{fakeMachine: m, action: a}, calls
}

func TestAnActionRunsInItsStateAndMovesNothing(t *testing.T) {
	var calls [][]entity.RuntimeID
	// The row has no request, so the Step of the state does not apply, and the Action does.
	m, _ := newActionMachine(fakeAction{phase: "start", kind: Done, calls: &calls}, "")
	rs, err := newStepRunners[string, string](m, testOptions())
	if err != nil || len(rs) != 2 {
		t.Fatalf("runners = %d, err %v; want the Step and the Action", len(rs), err)
	}
	if rs[1].phase() != "start" {
		t.Fatalf("phase = %q, want start", rs[1].phase())
	}
	res, err := rs[1].step(t.Context(), []entity.RuntimeID{thingID(1)})
	if err != nil || len(res.moved) != 0 || len(res.failures) != 0 || len(calls) != 1 {
		t.Fatalf("action = %+v, err %v, calls %v; want one call, no move and no failure", res, err, calls)
	}
}

func TestAnActionThatDidNotCommitFailsInItsStateAndPhase(t *testing.T) {
	var calls [][]entity.RuntimeID
	m, _ := newActionMachine(fakeAction{phase: "start", fail: true, calls: &calls}, "x")
	rs, err := newStepRunners[string, string](m, testOptions())
	if err != nil {
		t.Fatal(err)
	}
	res, err := rs[1].step(t.Context(), []entity.RuntimeID{thingID(1)})
	if err != nil || len(res.failures) != 1 {
		t.Fatalf("action = %+v, err %v; want one failure", res, err)
	}
	if f := res.failures[0].Failure; f.State != "s" || f.Phase != "start" || f.Code != "" {
		t.Fatalf("failure = %+v, want the state s and the phase start", f)
	}
}

func TestAnActionPhaseOfAStepIsAnError(t *testing.T) {
	var calls [][]entity.RuntimeID
	m, _ := newActionMachine(fakeAction{phase: "go", calls: &calls}, "x")
	if _, err := newStepRunners[string, string](m, testOptions()); err == nil {
		t.Fatal("newStepRunners = nil, want an error for the phase of a Step")
	}
}

// sharedLeases is one lease table two workers use: a name is held by one holder until it is
// released.
type sharedLeases struct {
	mu     sync.Mutex
	holder map[string]string
	term   int64
}

func (s *sharedLeases) TryAcquire(_ context.Context, name, holder string, _ time.Duration) (worker.Lease, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if h, ok := s.holder[name]; ok && h != holder {
		return worker.Lease{}, false, nil
	}
	s.holder[name] = holder
	s.term++
	return worker.Lease{Name: name, Holder: holder, Term: s.term}, true, nil
}

func (s *sharedLeases) Renew(context.Context, worker.Lease, time.Duration) (bool, error) {
	return true, nil
}

func (s *sharedLeases) Release(_ context.Context, l worker.Lease) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.holder, l.Name)
	return nil
}

type countJob struct{ started chan string }

func (j countJob) Name() string { return "count" }

func (j countJob) Run(ctx context.Context) error {
	j.started <- "run"
	<-ctx.Done()
	return nil
}

func newJobWorker(t *testing.T, holder string, leases LeaseStore, c *fakeClock) *Worker {
	t.Helper()
	w, err := NewWorker(
		Config{Holder: holder, LeaseTTL: leaseTTL},
		Deps{Leases: leases, Notifications: make(chan worker.Notification), Failures: newFakeFailures(c), Clock: c},
	)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func TestARoutineRunsInOneOfTwoWorkers(t *testing.T) {
	leases := &sharedLeases{holder: map[string]string{}}
	c := newFakeClock()
	job := countJob{started: make(chan string, 4)}
	var runs []*testRun
	for _, holder := range []string{"worker-1", "worker-2"} {
		w := newJobWorker(t, holder, leases, c)
		if err := w.RegisterRoutine("sweep", job); err != nil {
			t.Fatalf("RegisterRoutine: %v", err)
		}
		runs = append(runs, startRun(t, w))
	}
	recv(t, job.started)
	// Rounds of both workers pass, the one that does not hold the lease tries again each
	// round, and the job does not start a second time.
	for range 3 {
		recv(t, c.armed)
		recv(t, c.armed)
		c.Advance(leaseTTL / 3)
	}
	recv(t, c.armed)
	recv(t, c.armed)
	if n := len(job.started); n != 0 {
		t.Fatalf("the job started %d more times in the other worker, want none", n)
	}
	for _, r := range runs {
		if err := r.Stop(); err != nil {
			t.Fatalf("run = %v, want nil", err)
		}
	}
}

func TestRegisterRoutineRejectsABadRegistration(t *testing.T) {
	c := newFakeClock()
	w := newJobWorker(t, "worker-1", newScriptedLeases(), c)
	job := newBlockingJob()
	if err := w.RegisterRoutine("", job); err == nil {
		t.Error("empty name registered, want an error")
	}
	if err := w.RegisterRoutine("sweep", nil); err == nil {
		t.Error("nil job registered, want an error")
	}
	if err := w.RegisterRoutine("sweep", job); err != nil {
		t.Fatal(err)
	}
	if err := w.RegisterRoutine("sweep", job); err == nil {
		t.Error("duplicate name registered, want an error")
	}
	if err := Register(w, &fakeMachine{}, testOptions()); err != nil {
		t.Fatal(err)
	}
	if err := w.RegisterRoutine(string(thingType), job); err == nil {
		t.Error("the name of a Machine type registered, want an error")
	}
	w2 := newJobWorker(t, "worker-1", newScriptedLeases(), c)
	if err := w2.RegisterRoutine(string(thingType), job); err != nil {
		t.Fatal(err)
	}
	if err := Register(w2, &fakeMachine{}, testOptions()); err == nil {
		t.Error("a Machine of the name of a routine registered, want an error")
	}
	run := startRun(t, w)
	defer func() { _ = run.Stop() }()
	recv(t, w.deps.Leases.(*scriptedLeases).tries)
	if err := w.RegisterRoutine("late", job); err == nil {
		t.Error("registered after Run, want an error")
	}
}

func TestAnActionWakesTheScansOnlyWithApplied(t *testing.T) {
	for _, c := range []struct {
		kind ResultKind
		want int
	}{{Done, 0}, {Applied, 1}} {
		kind, want := c.kind, c.want
		var calls [][]entity.RuntimeID
		m, _ := newActionMachine(fakeAction{phase: "start", kind: kind, calls: &calls}, "x")
		rs, err := newStepRunners[string, string](m, testOptions())
		if err != nil {
			t.Fatal(err)
		}
		res, err := rs[1].step(t.Context(), []entity.RuntimeID{thingID(1)})
		if err != nil || len(res.moved) != want {
			t.Fatalf("%s: moved = %v, err %v; want %d rows to wake the scans", kind, res.moved, err, want)
		}
	}
}

func TestAStepCannotReturnApplied(t *testing.T) {
	m, _ := oneStep(fakeStep{kind: Applied})
	res, err := stepOf(t, m)
	if err != nil || len(res.moved) != 0 || len(res.failures) != 2 {
		t.Fatalf("step = %+v, err %v; want a failure of each row", res, err)
	}
}

func TestAnActionPhaseOfAnotherStateRegisters(t *testing.T) {
	var calls [][]entity.RuntimeID
	// The Step leaves s; the Action of state s has the phase of a Step that leaves t.
	m, _ := newActionMachine(fakeAction{phase: "other", calls: &calls}, "x")
	m.steps = append(m.steps, fakeStep{t: tr("other", "t", "x", "u"), calls: &calls})
	if _, err := newStepRunners[string, string](m, testOptions()); err != nil {
		t.Fatalf("newStepRunners = %v, want nil", err)
	}
}

// reportMachine has targets in s that no report has come for: its Action asks for each of
// them every time its Candidates returns it.
type reportMachine struct {
	ids   []entity.RuntimeID
	kind  ResultKind
	clock *fakeClock
	calls chan recCall
	// ids is read by Candidates only, so no lock.
}

func (m *reportMachine) Type() entity.Type { return thingType }

func (m *reportMachine) Current(_ context.Context, ids []entity.RuntimeID) ([]worker.Row[string, string], error) {
	var out []worker.Row[string, string]
	for _, id := range ids {
		out = append(out, worker.Row[string, string]{ID: id, State: "s"})
	}
	return out, nil
}

func (m *reportMachine) Steps() []Step[string, string] { return nil }

func (m *reportMachine) Actions() []Action[string, string] {
	return []Action[string, string]{reportAction{m: m}}
}

type reportAction struct{ m *reportMachine }

func (a reportAction) Phase() string { return "request" }
func (a reportAction) State() string { return "s" }

// Candidates leaves out skip before it applies limit, as the query of an Action does.
func (a reportAction) Candidates(_ context.Context, _ Backoff, skip []entity.RuntimeID, limit int) ([]entity.RuntimeID, error) {
	var out []entity.RuntimeID
	for _, id := range a.m.ids {
		if !slices.Contains(skip, id) && len(out) < limit {
			out = append(out, id)
		}
	}
	return out, nil
}

func (a reportAction) Apply(_ context.Context, rows []worker.Row[string, string]) ([]Result, error) {
	out := make([]Result, len(rows))
	for i, r := range rows {
		a.m.calls <- recCall{phase: string(r.ID.UUID[15] + '0'), at: a.m.clock.Now()}
		out[i] = Result{Kind: a.m.kind}
	}
	return out, nil
}

// An Action asks for each target once in Options.PollInterval, whether its Apply returns Done
// or Applied (which wakes the scans), and more targets than the limit of a scan are all asked
// for: the targets asked for do not fill the limit of the next scan.
func TestAnActionAsksForEachTargetOncePerPollInterval(t *testing.T) {
	for _, kind := range []ResultKind{Done, Applied} {
		t.Run(string(kind), func(t *testing.T) {
			c := newFakeClock()
			m := &reportMachine{kind: kind, clock: c, calls: make(chan recCall, 64)}
			for n := byte(1); n <= 5; n++ {
				m.ids = append(m.ids, thingID(n))
			}
			opts := testOptions()
			opts.Batch = 2
			startJobWith(t, m, opts, loopDeps(c, newFakeFailures(c)))

			first := map[string]time.Time{}
			for range m.ids {
				call := driveBy(t, c, m.calls, 50*time.Millisecond)
				if _, dup := first[call.phase]; dup {
					t.Fatalf("target %s asked for again before the others, want the five targets first", call.phase)
				}
				first[call.phase] = call.at
			}
			call := driveBy(t, c, m.calls, 50*time.Millisecond)
			if got := call.at.Sub(first[call.phase]); got < testPoll {
				t.Fatalf("target %s asked for again after %s, want at least the poll interval %s", call.phase, got, testPoll)
			}
		})
	}
}

// A new run of the lease job asks for the targets again.
func TestANewRunAsksAgain(t *testing.T) {
	c := newFakeClock()
	m := &reportMachine{kind: Done, clock: c, calls: make(chan recCall, 64), ids: []entity.RuntimeID{thingID(1)}}
	runners, err := newStepRunners[string, string](m, testOptions())
	if err != nil {
		t.Fatal(err)
	}
	ts := &typeSessions{}
	s := newStepSession(runners[0], ts, loopDeps(c, newFakeFailures(c)))
	s.remember([]entity.RuntimeID{thingID(1)})
	if got := s.skipped(); len(got) != 1 {
		t.Fatalf("skipped = %v, want the target", got)
	}
	s.begin()
	if got := s.skipped(); len(got) != 0 {
		t.Fatalf("skipped after a new run = %v, want none", got)
	}
	s.remember([]entity.RuntimeID{thingID(1)})
	c.Advance(testPoll)
	if got := s.skipped(); len(got) != 0 {
		t.Fatalf("skipped after the poll interval = %v, want none and the entry forgotten", got)
	}
	if len(s.requested) != 0 {
		t.Fatalf("requested = %v, want it empty so the memory does not grow", s.requested)
	}
}

func TestATypeRoutineRunsUnderTheLeaseOfItsType(t *testing.T) {
	c := newFakeClock()
	leases := newScriptedLeases()
	w := newJobWorker(t, "worker-1", leases, c)
	job := newBlockingJob()
	if err := w.RegisterTypeRoutine(thingType, job); err == nil {
		t.Error("registered for a type with no Machine, want an error")
	}
	if err := Register(w, &fakeMachine{}, testOptions()); err != nil {
		t.Fatal(err)
	}
	if err := w.RegisterTypeRoutine(thingType, nil); err == nil {
		t.Error("nil job registered, want an error")
	}
	if err := w.RegisterTypeRoutine(thingType, job); err != nil {
		t.Fatal(err)
	}
	run := startRun(t, w)
	recv(t, job.started)
	if err := run.Stop(); err != nil {
		t.Fatalf("run = %v, want nil", err)
	}
	recv(t, job.stopped)
	if err := w.RegisterTypeRoutine(thingType, job); err == nil {
		t.Error("registered after Run, want an error")
	}
}
