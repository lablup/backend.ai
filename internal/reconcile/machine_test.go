package reconcile

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/worker"
)

const thingType entity.Type = "thing"

func thingID(n byte) entity.RuntimeID {
	return entity.RuntimeID{Type: thingType, UUID: uuid.UUID{15: n}}
}

// ErrMachine is the error the fake Machine and Step return when told to fail.
var ErrMachine = errors.New("machine failed")

// fakeMachine is a Machine with fixed rows.
type fakeMachine struct {
	rows      []worker.Row[string, string]
	failRead  bool
	panicRead bool
	steps     []Step[string, string]
}

func (m *fakeMachine) Type() entity.Type { return thingType }

func (m *fakeMachine) Current(_ context.Context, ids []entity.RuntimeID) ([]worker.Row[string, string], error) {
	if m.panicRead {
		panic("current panicked")
	}
	if m.failRead {
		return nil, ErrMachine
	}
	var out []worker.Row[string, string]
	for _, row := range m.rows {
		if slices.Contains(ids, row.ID) {
			out = append(out, row)
		}
	}
	return out, nil
}

func (m *fakeMachine) Steps() []Step[string, string] { return m.steps }

func (m *fakeMachine) ids() []entity.RuntimeID {
	ids := make([]entity.RuntimeID, 0, len(m.rows))
	for _, row := range m.rows {
		ids = append(ids, row.ID)
	}
	return ids
}

// fakeStep is a Step that returns kind for each row (kinds for the rows it names), or fails,
// panics or returns one result too few when told to. It fails a call with the row failOn.
// It adds the rows of each call to calls. Candidates fails or panics when failScan or
// panicScan is set and otherwise returns cands.
type fakeStep struct {
	t         worker.Transition[string, string]
	cands     []entity.RuntimeID
	failScan  bool
	panicScan bool
	kind      ResultKind
	kinds     map[entity.RuntimeID]ResultKind
	failOn    entity.RuntimeID
	fail      bool
	panics    bool
	short     bool
	calls     *[][]entity.RuntimeID
}

func (s fakeStep) Transition() worker.Transition[string, string] { return s.t }

func (s fakeStep) Candidates(context.Context, Backoff, int) ([]entity.RuntimeID, error) {
	if s.panicScan {
		panic("candidates panicked")
	}
	if s.failScan {
		return nil, ErrMachine
	}
	return s.cands, nil
}

func (s fakeStep) Apply(_ context.Context, rows []worker.Row[string, string]) ([]Result, error) {
	ids := make([]entity.RuntimeID, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	*s.calls = append(*s.calls, ids)
	if s.panics {
		panic("step panicked")
	}
	if s.fail || slices.Contains(ids, s.failOn) {
		return nil, ErrMachine
	}
	results := make([]Result, len(rows))
	for i, row := range rows {
		results[i] = Result{Kind: s.kind}
		if k, ok := s.kinds[row.ID]; ok {
			results[i] = Result{Kind: k}
		}
	}
	if s.short {
		results = results[1:]
	}
	return results, nil
}

func tr(phase, from, desired, to string) worker.Transition[string, string] {
	return worker.Transition[string, string]{Phase: phase, From: from, Desired: desired, To: to}
}

func testOptions() Options {
	return Options{
		Workers:      2,
		Batch:        10,
		Backoff:      Backoff{Base: testBase, Max: 8 * testBase},
		PollInterval: testPoll,
		PollSlack:    testPoll / 10,
		ScanGap:      testGap,
	}
}

func row(n byte, state, desired string) worker.Row[string, string] {
	return worker.Row[string, string]{ID: thingID(n), State: state, Desired: desired}
}

// oneStep returns a Machine with two rows in state s with desired x, and its Step s→t.
func oneStep(s fakeStep) (*fakeMachine, *[][]entity.RuntimeID) {
	var calls [][]entity.RuntimeID
	s.t = tr("go", "s", "x", "t")
	s.calls = &calls
	m := &fakeMachine{
		rows:  []worker.Row[string, string]{row(1, "s", "x"), row(2, "s", "x")},
		steps: []Step[string, string]{s},
	}
	return m, &calls
}

// runnersOf returns the runners of the Steps of m.
func runnersOf(t *testing.T, m *fakeMachine) []runner {
	t.Helper()
	rs, err := newStepRunners[string, string](m, testOptions())
	if err != nil {
		t.Fatalf("newStepRunners: %v", err)
	}
	return rs
}

// reversedMachine reads the rows in the reverse of the order it is asked for.
type reversedMachine struct{ *fakeMachine }

func (m reversedMachine) Current(ctx context.Context, ids []entity.RuntimeID) ([]worker.Row[string, string], error) {
	rows, err := m.fakeMachine.Current(ctx, ids)
	slices.SortFunc(rows, func(a, b worker.Row[string, string]) int {
		return slices.Index(ids, b.ID) - slices.Index(ids, a.ID)
	})
	return rows, err
}

func TestAnOrderedStepAppliesTheRowsInTheOrderOfTheTargets(t *testing.T) {
	m, calls := oneStep(fakeStep{})
	ordered := tr("go", "s", "x", "t")
	ordered.Ordered = true
	m.steps = []Step[string, string]{withScan(m.steps[0], func(s *fakeStep) { s.t = ordered })}
	rs, err := newStepRunners[string, string](reversedMachine{m}, testOptions())
	if err != nil {
		t.Fatalf("newStepRunners: %v", err)
	}
	want := []entity.RuntimeID{thingID(2), thingID(1)}
	if _, err := rs[0].step(t.Context(), want); err != nil {
		t.Fatalf("step: %v", err)
	}
	if len(*calls) != 1 || !slices.Equal((*calls)[0], want) {
		t.Fatalf("applied = %v, want one call of %v", *calls, want)
	}
}

// stepOf applies the first Step of m to every row of m.
func stepOf(t *testing.T, m *fakeMachine) (stepResult, error) {
	t.Helper()
	return runnersOf(t, m)[0].step(t.Context(), m.ids())
}

func TestStepAppliesOnlyTheRowsInItsStateOnce(t *testing.T) {
	m, calls := oneStep(fakeStep{kind: Done})
	m.steps = append(m.steps, fakeStep{t: tr("next", "t", "x", "u"), kind: Done, calls: calls})
	m.rows = append(m.rows, row(3, "t", "x"))
	rs := runnersOf(t, m)

	res, err := rs[0].step(t.Context(), m.ids())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.EqualFunc(*calls, [][]entity.RuntimeID{{thingID(1), thingID(2)}}, slices.Equal) {
		t.Fatalf("calls = %v, want one call with rows 1 and 2", *calls)
	}
	if !slices.Equal(res.moved, []entity.RuntimeID{thingID(1), thingID(2)}) || len(res.failures) != 0 {
		t.Fatalf("result = %+v, want rows 1 and 2 moved and no failure", res)
	}
	res, err = rs[1].step(t.Context(), m.ids())
	if err != nil || !slices.Equal(res.moved, []entity.RuntimeID{thingID(3)}) {
		t.Fatalf("next step = %+v, err %v; want row 3 moved", res, err)
	}
}

func TestStepWithoutWorkCallsNoStep(t *testing.T) {
	cases := map[string]func(m *fakeMachine){
		"no row":        func(m *fakeMachine) { m.rows = nil },
		"no request":    func(m *fakeMachine) { m.rows[0].Desired, m.rows[1].Desired = "", "" },
		"another state": func(m *fakeMachine) { m.rows[0].State, m.rows[1].State = "t", "t" },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			m, calls := oneStep(fakeStep{kind: Done})
			ids := m.ids()
			change(m)
			res, err := runnersOf(t, m)[0].step(t.Context(), ids)
			if err != nil || len(*calls) != 0 || len(res.moved) != 0 || len(res.failures) != 0 {
				t.Fatalf("step = %+v, err %v, calls %v; want nothing", res, err, *calls)
			}
		})
	}
}

func TestStepRetryStaleAndWaitMoveNothingAndRecordNothing(t *testing.T) {
	for _, kind := range []ResultKind{Retry, Stale, Wait} {
		m, _ := oneStep(fakeStep{kind: kind})
		res, err := stepOf(t, m)
		if err != nil || len(res.moved) != 0 || len(res.failures) != 0 {
			t.Errorf("%s: step = %+v, err %v; want nothing moved and no failure for the loop", kind, res, err)
		}
	}
}

func TestStepThatDidNotCommitFailsEveryRowInTheCurrentState(t *testing.T) {
	cases := map[string]struct {
		step    fakeStep
		message string
	}{
		"error":        {step: fakeStep{fail: true}, message: ErrMachine.Error()},
		"panic":        {step: fakeStep{panics: true}, message: "step panicked"},
		"unknown kind": {step: fakeStep{kind: "odd"}, message: "unknown result kind"},
		"result count": {step: fakeStep{kind: Done, short: true}, message: "1 results for 2 rows"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			m, _ := oneStep(tc.step)
			res, err := stepOf(t, m)
			if err != nil || len(res.moved) != 0 || len(res.failures) != 2 {
				t.Fatalf("step = %+v, err %v; want a failure of each row", res, err)
			}
			for i, r := range res.failures {
				f := r.Failure
				if r.Target != thingID(byte(i+1)) || f.State != "s" || f.Phase != "go" || f.Code != "" ||
					!strings.Contains(f.Message, tc.message) {
					t.Fatalf("failure %d = %+v, want state s, phase go, no code, message with %q", i, r, tc.message)
				}
			}
		})
	}
}

func TestStepSplitsABatchThatDidNotCommitSoTheOtherRowsMove(t *testing.T) {
	m, calls := oneStep(fakeStep{kind: Done, failOn: thingID(2)})
	m.rows = append(m.rows, row(3, "s", "x"), row(4, "s", "x"))

	res, err := stepOf(t, m)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(res.moved, []entity.RuntimeID{thingID(1), thingID(3), thingID(4)}) {
		t.Fatalf("moved = %v, want the rows other than 2; calls %v", res.moved, *calls)
	}
	if len(res.failures) != 1 || res.failures[0].Target != thingID(2) || res.failures[0].Failure.Code != "" {
		t.Fatalf("failures = %+v, want row 2 with no code", res.failures)
	}
}

func TestStepMovesOnlyTheDoneRowsOfMixedResults(t *testing.T) {
	m, _ := oneStep(fakeStep{kind: Done, kinds: map[entity.RuntimeID]ResultKind{thingID(2): Retry, thingID(3): Stale, thingID(4): Wait}})
	m.rows = append(m.rows, row(3, "s", "x"), row(4, "s", "x"))

	res, err := stepOf(t, m)
	if err != nil || !slices.Equal(res.moved, []entity.RuntimeID{thingID(1)}) || len(res.failures) != 0 {
		t.Fatalf("step = %+v, err %v; want only row 1 moved and no failure for the loop", res, err)
	}
}

func TestMachineReadAndStepScanFailuresAreErrors(t *testing.T) {
	cases := map[string]func(m *fakeMachine){
		"error": func(m *fakeMachine) {
			m.failRead = true
			m.steps[0] = withScan(m.steps[0], func(s *fakeStep) { s.failScan = true })
		},
		"panic": func(m *fakeMachine) {
			m.panicRead = true
			m.steps[0] = withScan(m.steps[0], func(s *fakeStep) { s.panicScan = true })
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			m, calls := oneStep(fakeStep{kind: Done})
			ids := m.ids()
			change(m)
			r := runnersOf(t, m)[0]
			if _, err := r.step(t.Context(), ids); err == nil || len(*calls) != 0 {
				t.Fatalf("step error = %v, calls %v; want an error without a call", err, *calls)
			}
			if _, err := r.candidates(t.Context(), nil, 1); err == nil {
				t.Fatal("candidates error = nil, want an error")
			}
		})
	}
}

func withScan(s Step[string, string], change func(s *fakeStep)) Step[string, string] {
	f := s.(fakeStep)
	change(&f)
	return f
}

func testWorker(t *testing.T) *Worker {
	t.Helper()
	c := newFakeClock()
	deps := Deps{Leases: newScriptedLeases(), Notifications: make(chan worker.Notification), Failures: newFakeFailures(c), Clock: c}
	w, err := NewWorker(Config{Holder: "worker-1", LeaseTTL: leaseTTL}, deps)
	if err != nil {
		t.Fatalf("NewWorker: %v", err)
	}
	return w
}

func TestRegisterRejectsInvalid(t *testing.T) {
	valid := func() *fakeMachine { m, _ := oneStep(fakeStep{}); return m }
	cases := map[string]struct {
		machine func() *fakeMachine
		opts    func(o *Options)
	}{
		"no workers":       {machine: valid, opts: func(o *Options) { o.Workers = 0 }},
		"no batch":         {machine: valid, opts: func(o *Options) { o.Batch = 0 }},
		"no backoff base":  {machine: valid, opts: func(o *Options) { o.Backoff.Base = 0 }},
		"max below base":   {machine: valid, opts: func(o *Options) { o.Backoff.Max = o.Backoff.Base - time.Second }},
		"no poll interval": {machine: valid, opts: func(o *Options) { o.PollInterval = 0 }},
		"no poll slack":    {machine: valid, opts: func(o *Options) { o.PollSlack = 0 }},
		"negative slack":   {machine: valid, opts: func(o *Options) { o.PollSlack = -time.Second }},
		"slack of a poll":  {machine: valid, opts: func(o *Options) { o.PollSlack = o.PollInterval }},
		"no scan gap":      {machine: valid, opts: func(o *Options) { o.ScanGap = 0 }},
		"duplicate step":   {machine: func() *fakeMachine { m := valid(); m.steps = append(m.steps, m.steps[0]); return m }, opts: func(*Options) {}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			opts := testOptions()
			tc.opts(&opts)
			if err := Register[string, string](testWorker(t), tc.machine(), opts); err == nil {
				t.Fatal("Register accepted it")
			}
		})
	}
}

func TestRegisterRejectsADuplicateTypeAndARunningWorker(t *testing.T) {
	w := testWorker(t)
	m, _ := oneStep(fakeStep{})
	if err := Register[string, string](w, m, testOptions()); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if err := Register[string, string](w, m, testOptions()); err == nil {
		t.Fatal("Register accepted a second machine of the type")
	}
	if got := w.Types(); !slices.Equal(got, []entity.Type{m.Type()}) {
		t.Fatalf("Types = %v, want the one registered type", got)
	}
	w.started.Store(true)
	w.types = nil
	if err := Register[string, string](w, m, testOptions()); err == nil {
		t.Fatal("Register accepted a machine after Run started")
	}
}

func TestNewWorkerRejectsInvalidSetting(t *testing.T) {
	c := newFakeClock()
	deps := Deps{Leases: newScriptedLeases(), Notifications: make(chan worker.Notification), Failures: newFakeFailures(c), Clock: c}
	valid := Config{Holder: "w", LeaseTTL: time.Second}
	cases := map[string]struct {
		cfg  Config
		deps Deps
	}{
		"no holder":              {cfg: Config{LeaseTTL: time.Second}, deps: deps},
		"no ttl":                 {cfg: Config{Holder: "w"}, deps: deps},
		"negative acquire delay": {cfg: Config{Holder: "w", LeaseTTL: time.Second, AcquireDelay: -time.Second}, deps: deps},
		"no deps":                {cfg: valid},
	}
	for name, tc := range cases {
		if _, err := NewWorker(tc.cfg, tc.deps); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
