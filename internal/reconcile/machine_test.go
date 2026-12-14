package reconcile

import (
	"context"
	"errors"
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

// fakeMachine is a Machine with one row.
type fakeMachine struct {
	row       worker.Row[string, string]
	noRow     bool
	failRead  bool
	panicRead bool
	steps     []Step[string, string]
}

func (m *fakeMachine) Type() entity.Type { return thingType }

func (m *fakeMachine) Candidates(context.Context, Backoff, int) ([]entity.RuntimeID, error) {
	if m.panicRead {
		panic("candidates panicked")
	}
	if m.failRead {
		return nil, ErrMachine
	}
	return []entity.RuntimeID{m.row.ID}, nil
}

func (m *fakeMachine) Current(context.Context, entity.RuntimeID) (worker.Row[string, string], bool, error) {
	if m.panicRead {
		panic("current panicked")
	}
	if m.failRead {
		return worker.Row[string, string]{}, false, ErrMachine
	}
	return m.row, !m.noRow, nil
}

func (m *fakeMachine) Steps() []Step[string, string] { return m.steps }

// fakeStep is a Step that returns res, or fails or panics when told to.
type fakeStep struct {
	t      worker.Transition[string, string]
	res    Result
	fail   bool
	panics bool
	calls  *int
}

func (s fakeStep) Transition() worker.Transition[string, string] { return s.t }

func (s fakeStep) Apply(context.Context, worker.Row[string, string]) (Result, error) {
	*s.calls++
	if s.panics {
		panic("step panicked")
	}
	if s.fail {
		return Result{}, ErrMachine
	}
	return s.res, nil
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
		ScanGap:      testGap,
	}
}

// oneStep returns a Machine whose row is in state s with desired x, and its Step s→t.
func oneStep(s fakeStep) (*fakeMachine, *int) {
	calls := 0
	s.t = tr("go", "s", "x", "t")
	s.calls = &calls
	m := &fakeMachine{
		row:   worker.Row[string, string]{ID: thingID(1), State: "s", Desired: "x"},
		steps: []Step[string, string]{s},
	}
	return m, &calls
}

func stepOf(t *testing.T, m *fakeMachine) (Result, bool, error) {
	t.Helper()
	r, err := newMachineRunner[string, string](m, testOptions())
	if err != nil {
		t.Fatalf("newMachineRunner: %v", err)
	}
	return r.step(t.Context(), m.row.ID)
}

func TestStepAppliesTheMatchingStepOnce(t *testing.T) {
	m, calls := oneStep(fakeStep{res: Result{Kind: Done}})
	m.steps = append(m.steps, fakeStep{t: tr("next", "t", "x", "u"), calls: calls})

	res, applied, err := stepOf(t, m)
	if err != nil || !applied || res.Kind != Done || *calls != 1 {
		t.Fatalf("step = %+v, applied %v, err %v, calls %d; want Done, applied, one call", res, applied, err, *calls)
	}
}

func TestStepWithoutWorkIsDone(t *testing.T) {
	cases := map[string]func(m *fakeMachine){
		"no row":        func(m *fakeMachine) { m.noRow = true },
		"no request":    func(m *fakeMachine) { m.row.Desired = "" },
		"no step match": func(m *fakeMachine) { m.row.State = "t" },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			m, calls := oneStep(fakeStep{res: Result{Kind: Done}})
			change(m)
			res, applied, err := stepOf(t, m)
			if err != nil || applied || res.Kind != Done || *calls != 0 {
				t.Fatalf("step = %+v, applied %v, err %v, calls %d; want Done without a call", res, applied, err, *calls)
			}
		})
	}
}

func TestStepFailureIsRetryInTheCurrentState(t *testing.T) {
	cases := map[string]struct {
		step    fakeStep
		code    string
		message string
	}{
		"retry":        {step: fakeStep{res: Result{Kind: Retry, Failure: worker.Failure{Phase: "go", Code: "busy"}}}, code: "busy"},
		"error":        {step: fakeStep{fail: true}, message: ErrMachine.Error()},
		"panic":        {step: fakeStep{panics: true}, message: "step panicked"},
		"unknown kind": {step: fakeStep{res: Result{Kind: "odd"}}, message: "unknown result kind"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			m, _ := oneStep(tc.step)
			res, applied, err := stepOf(t, m)
			if err != nil || !applied || res.Kind != Retry {
				t.Fatalf("step = %+v, applied %v, err %v; want an applied Retry", res, applied, err)
			}
			f := res.Failure
			if f.State != "s" || f.To != "t" || f.Phase != "go" || f.Code != tc.code || !strings.Contains(f.Message, tc.message) {
				t.Fatalf("failure = %+v, want s to t, phase go, code %q, message with %q", f, tc.code, tc.message)
			}
		})
	}
}

func TestFailureOfARemovingStepGoesToDesired(t *testing.T) {
	calls := 0
	m := &fakeMachine{
		row:   worker.Row[string, string]{ID: thingID(1), State: "s", Desired: "gone"},
		steps: []Step[string, string]{fakeStep{t: worker.Transition[string, string]{Phase: "remove", From: "s", Desired: "gone", Removes: true}, fail: true, calls: &calls}},
	}
	res, _, err := stepOf(t, m)
	if err != nil || res.Failure.State != "s" || res.Failure.To != "gone" {
		t.Fatalf("failure = %+v, err %v; want s to gone", res.Failure, err)
	}
}

func TestMachineReadFailureIsAnError(t *testing.T) {
	cases := map[string]func(m *fakeMachine){
		"error": func(m *fakeMachine) { m.failRead = true },
		"panic": func(m *fakeMachine) { m.panicRead = true },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			m, calls := oneStep(fakeStep{res: Result{Kind: Done}})
			change(m)
			r, err := newMachineRunner[string, string](m, testOptions())
			if err != nil {
				t.Fatalf("newMachineRunner: %v", err)
			}
			if _, _, err := r.step(t.Context(), m.row.ID); err == nil || *calls != 0 {
				t.Fatalf("step error = %v, calls %d; want an error without a call", err, *calls)
			}
			if _, err := r.candidates(t.Context(), 1); err == nil {
				t.Fatal("candidates error = nil, want an error")
			}
		})
	}
}

func testWorker(t *testing.T) *Worker {
	t.Helper()
	c := newFakeClock()
	deps := Deps{Leases: newScriptedLeases(), Listener: newFakeListener(), Failures: newFakeFailures(c), Clock: c}
	w, err := NewWorker(Config{Holder: "worker-1", LeaseTTL: leaseTTL, ListenRetry: testRetry}, deps)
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
	w.started.Store(true)
	w.job.all = nil
	if err := Register[string, string](w, m, testOptions()); err == nil {
		t.Fatal("Register accepted a machine after Run started")
	}
}

func TestNewWorkerRejectsInvalidSetting(t *testing.T) {
	c := newFakeClock()
	deps := Deps{Leases: newScriptedLeases(), Listener: newFakeListener(), Failures: newFakeFailures(c), Clock: c}
	valid := Config{Holder: "w", LeaseTTL: time.Second, ListenRetry: time.Second}
	cases := map[string]struct {
		cfg  Config
		deps Deps
	}{
		"no holder":       {cfg: Config{LeaseTTL: time.Second, ListenRetry: time.Second}, deps: deps},
		"no ttl":          {cfg: Config{Holder: "w", ListenRetry: time.Second}, deps: deps},
		"no listen retry": {cfg: Config{Holder: "w", LeaseTTL: time.Second}, deps: deps},
		"no deps":         {cfg: valid},
	}
	for name, tc := range cases {
		if _, err := NewWorker(tc.cfg, tc.deps); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
