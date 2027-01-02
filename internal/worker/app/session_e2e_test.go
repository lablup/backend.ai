package app_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/reconcile"
	"github.com/lablup/backend.ai/internal/runtime/fake"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
	workerhistory "github.com/lablup/backend.ai/internal/store/worker/history"
	leasestore "github.com/lablup/backend.ai/internal/store/worker/lease"
	workersession "github.com/lablup/backend.ai/internal/store/worker/session"
	"github.com/lablup/backend.ai/internal/store/worker/session/sessiontest"
	sessionmachine "github.com/lablup/backend.ai/internal/worker/machines/session"
)

// The agents have fixed ids so the placement, which takes the lowest id with room, is known.
const (
	agentAText = "00000000-0000-7000-8000-00000000000a"
	agentBText = "00000000-0000-7000-8000-00000000000b"
)

func agentAID() uuid.UUID { return uuid.MustParse(agentAText) }

func agentBID() uuid.UUID { return uuid.MustParse(agentBText) }

// env is the fixtures of sessiontest and a worker that runs the Machines of the session and the
// kernel on a runtime.
type env struct {
	*sessiontest.Env
	t    *testing.T
	pool *pgxpool.Pool
}

func newEnv(t *testing.T) *env {
	t.Helper()
	e := sessiontest.New(t, migrationtest.New(t))
	return &env{Env: e, t: t, pool: e.Pool}
}

// start runs a worker with the Machines of the session and the kernel on rt, until the test
// ends. A second start with the same holder after stop is a restart of the worker.
func (e *env) start(rt sessionmachine.Runtime) (stop func()) {
	e.t.Helper()
	return e.startWith(rt, sessionmachine.Options{})
}

// startWith is start with the options of the session Machine.
func (e *env) startWith(rt sessionmachine.Runtime, so sessionmachine.Options) (stop func()) {
	e.t.Helper()
	return e.startOn(rt, setup{options: so, workers: 1})
}

// setup is what a test changes of the worker.
type setup struct {
	options sessionmachine.Options
	// workers is reconcile.Options.Workers.
	workers int
	// wrap, when set, wraps the store of the Machine of the session.
	wrap func(sessionmachine.Store) sessionmachine.Store
}

// startOn is start with su.
func (e *env) startOn(rt sessionmachine.Runtime, su setup) (stop func()) {
	e.t.Helper()
	leases, err := leasestore.New(e.pool)
	if err != nil {
		e.t.Fatal(err)
	}
	failures, err := workerhistory.New(e.pool)
	if err != nil {
		e.t.Fatal(err)
	}
	notes := make(chan worker.Notification, 1)
	notes <- worker.Notification{Connected: true}
	w, err := reconcile.NewWorker(
		reconcile.Config{Holder: "e2e-" + uuid.Must(uuid.NewV7()).String(), LeaseTTL: 5 * time.Second},
		reconcile.Deps{Leases: leases, Notifications: notes, Failures: failures, Clock: reconcile.SystemClock{}},
	)
	if err != nil {
		e.t.Fatal(err)
	}
	wake, err := wakeup.New(e.pool, wakeup.Options{})
	if err != nil {
		e.t.Fatal(err)
	}
	secrets, err := secretcol.Config{}.Pool()
	if err != nil {
		e.t.Fatal(err)
	}
	store, err := workersession.New(e.pool, wake, secrets, workersession.Options{})
	if err != nil {
		e.t.Fatal(err)
	}
	set, err := sessionmachine.Actions(store, rt)
	if err != nil {
		e.t.Fatal(err)
	}
	var sessions sessionmachine.Store = store
	if su.wrap != nil {
		sessions = su.wrap(store)
	}
	ses, err := sessionmachine.New(sessions, su.options, set.Sessions...)
	if err != nil {
		e.t.Fatal(err)
	}
	ker, err := sessionmachine.NewKernel(store, set.Kernels...)
	if err != nil {
		e.t.Fatal(err)
	}
	opts := reconcile.Options{
		Workers: su.workers, Batch: 50, Backoff: reconcile.Backoff{Base: 50 * time.Millisecond, Max: 200 * time.Millisecond},
		PollInterval: 150 * time.Millisecond, PollSlack: 15 * time.Millisecond, ScanGap: 20 * time.Millisecond,
	}
	if err := reconcile.Register(w, ses, opts); err != nil {
		e.t.Fatal(err)
	}
	if err := reconcile.Register(w, ker, opts); err != nil {
		e.t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(requestctx.WithActor(e.t.Context(), requestctx.WorkerActor()))
	r := &running{t: e.t, cancel: cancel, done: make(chan struct{})}
	go func() {
		defer close(r.done)
		_ = w.Run(ctx)
	}()
	e.t.Cleanup(r.stop)
	return r.stop
}

// running is a started worker.
type running struct {
	t      *testing.T
	cancel context.CancelFunc
	done   chan struct{}
}

// stop ends the worker and waits for it. It can be called twice.
func (r *running) stop() {
	defer r.cancel()
	r.cancel()
	select {
	case <-r.done:
	case <-time.After(stopWithin):
		r.t.Error("the worker did not stop")
	}
}

// waitUntil checks cond until it holds or waitFor passes.
func (e *env) waitUntil(what string, cond func() bool) {
	e.t.Helper()
	deadline := time.Now().Add(waitFor)
	for !cond() {
		if time.Now().After(deadline) {
			e.t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(checkEvery)
	}
}

func (e *env) state(id uuid.UUID) string { return e.State(id) }

func (e *env) waitState(id uuid.UUID, want string) {
	e.t.Helper()
	e.waitUntil("session "+id.String()+" to be "+want, func() bool { return e.State(id) == want })
}

// occupied returns the reserved and the used cpu of the agent.
func (e *env) occupied(agent uuid.UUID) (reserved, used int) { return e.Occupied(agent) }

// transitions returns the states a session moved to, in order.
func (e *env) transitions(id uuid.UUID) []string {
	e.t.Helper()
	rows, err := e.pool.Query(e.t.Context(), `SELECT to_state FROM transition_history
		WHERE target_type = 'session' AND target_id = $1 AND category = 'state' AND from_state IS DISTINCT FROM to_state
		ORDER BY created_at, id`, id)
	if err != nil {
		e.t.Fatal(err)
	}
	got, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		e.t.Fatal(err)
	}
	return got
}

func (e *env) setDesired(id uuid.UUID, desired string, force bool) {
	e.t.Helper()
	if _, err := e.pool.Exec(e.t.Context(), `UPDATE sessions SET desired_state = $2, force_requested_at = CASE WHEN $3 THEN now() END, updated_at = now() WHERE id = $1`, id, desired, force); err != nil {
		e.t.Fatal(err)
	}
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// kernelCount returns the number of kernels of the session.
func (e *env) kernelCount(id uuid.UUID) int {
	e.t.Helper()
	var n int
	if err := e.pool.QueryRow(e.t.Context(), `SELECT count(*) FROM kernels WHERE session_id = $1`, id).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

// flaky is the fake runtime whose first prepare request and first terminate request fail, so the
// history gets a row for the phase of each.
type flaky struct {
	fake.TargetedKernels
	prepared   atomic.Bool
	terminated atomic.Bool
}

func (f *flaky) PrepareKernel(ctx context.Context, r session.KernelRequest) (session.Reply, error) {
	if !f.prepared.Swap(true) {
		return session.Reply{}, errors.New("the first prepare fails")
	}
	return f.TargetedKernels.PrepareKernel(ctx, r)
}

func (f *flaky) TerminateKernel(ctx context.Context, t session.KernelTarget) error {
	if !f.terminated.Swap(true) {
		return errors.New("the first terminate fails")
	}
	return f.TargetedKernels.TerminateKernel(ctx, t)
}

// phases returns the phases of the history rows of the session.
func (e *env) phases(id uuid.UUID) []string {
	e.t.Helper()
	rows, err := e.pool.Query(e.t.Context(), `SELECT DISTINCT phase FROM transition_history
		WHERE target_type = 'session' AND target_id = $1 AND phase IS NOT NULL ORDER BY phase`, id)
	if err != nil {
		e.t.Fatal(err)
	}
	got, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		e.t.Fatal(err)
	}
	return got
}

// A session goes from pending to running with the fake runtime, with a history row for each
// state, and from running to terminated after the desired state terminated. The history rows of
// the Actions carry the phases prepare_kernels and terminate_kernels.
func TestASessionRunsOnTheFakeRuntime(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.AddAgent(agentAID(), e.GroupA, 8)
	id, kernel := e.AddSession(e.GroupA, "run")
	rt := &flaky{TargetedKernels: fake.NewTargetedKernels()}
	e.start(rt)
	e.waitState(id, "running")
	want := []string{"preparing", "creating", "running"}
	if got := e.transitions(id); !equal(got, want) {
		t.Fatalf("history = %v, want %v", got, want)
	}
	if reserved, used := e.occupied(agentAID()); reserved != 0 || used != sessiontest.CPUPerSession {
		t.Fatalf("agent occupied reserved %d used %d, want 0 and %d", reserved, used, sessiontest.CPUPerSession)
	}
	if got := e.kernelCount(id); got != 1 {
		t.Fatalf("kernels = %d, want 1", got)
	}
	// The Action asks again once PollInterval has passed with no observation of the kernel
	// recorded, so the count depends on timing. The request is idempotent: the count is not
	// fixed, the history and the occupancy above show one effect.
	if n := rt.Creates(kernel.String()); n < 1 {
		t.Fatalf("create requests = %d, want at least 1", n)
	}
	e.setDesired(id, "terminated", false)
	e.waitState(id, "terminated")
	// The release of the run follows the end of its last kernel.
	released := entity.SessionRun{Session: entity.NewID[entity.SessionKind](id), MainKernel: entity.NewFieldID[entity.KernelKind](kernel)}
	for deadline := time.Now().Add(30 * time.Second); !slices.Contains(rt.Released(), released); time.Sleep(checkEvery) {
		if time.Now().After(deadline) {
			t.Fatalf("released runs = %v, want %v", rt.Released(), released)
		}
	}
	phases := e.phases(id)
	for _, p := range []string{session.PhasePrepareKernels, session.PhaseTerminateKernels} {
		if !slices.Contains(phases, p) {
			t.Fatalf("history phases = %v, want %s among them", phases, p)
		}
	}
}

// Two sessions of a user at a limit of one concurrent session in group A: the second session of
// group A waits and the session of group B runs. When the first session of group A ends, the
// waiting one runs.
func TestALimitBlocksOneResourceGroupOnly(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.AddAgent(agentAID(), e.GroupA, 8)
	e.AddAgent(agentBID(), e.GroupB, 8)
	e.LimitUser(e.GroupA, 1)
	first, _ := e.AddSession(e.GroupA, "first")
	rt := fake.NewTargetedKernels()
	e.start(rt)
	e.waitState(first, "running")

	blocked, _ := e.AddSession(e.GroupA, "blocked")
	other, _ := e.AddSession(e.GroupB, "other")
	e.waitState(other, "running")
	time.Sleep(10 * checkEvery)
	if got := e.state(blocked); got != "pending" {
		t.Fatalf("session at the limit = %s, want pending", got)
	}

	e.setDesired(first, "terminated", false)
	e.waitState(first, "terminated")
	e.waitState(blocked, "running")
}

// The runtime runs a kernel on another agent than the one it was placed on: the kernel takes the
// actual agent and the occupied quantities of both agents are right.
func TestAKernelOnAnotherAgentMovesTheOccupancy(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.AddAgent(agentAID(), e.GroupA, 8)
	e.AddAgent(agentBID(), e.GroupA, 8)
	id, kernel := e.AddSession(e.GroupA, "moved")
	rt := fake.NewTargetedKernels()
	rt.RunOn(kernel.String(), entity.NewID[entity.AgentKind](agentBID()))
	e.start(rt)
	e.waitState(id, "running")
	var agent uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `SELECT agent_id FROM kernels WHERE id = $1`, kernel).Scan(&agent); err != nil {
		t.Fatal(err)
	}
	if agent != agentBID() {
		t.Fatalf("kernel agent = %s, want %s", agent, agentBID())
	}
	if r, u := e.occupied(agentAID()); r != 0 || u != 0 {
		t.Fatalf("placed agent reserved %d used %d, want 0 and 0", r, u)
	}
	if r, u := e.occupied(agentBID()); r != 0 || u != sessiontest.CPUPerSession {
		t.Fatalf("actual agent reserved %d used %d, want 0 and %d", r, u, sessiontest.CPUPerSession)
	}
}

// The runtime no longer knows a running kernel: the session terminates and the agent has its
// quantity back.
func TestAKernelThatDisappearsEndsTheSessionAndFreesTheAgent(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.AddAgent(agentAID(), e.GroupA, 8)
	id, kernel := e.AddSession(e.GroupA, "gone")
	rt := fake.NewTargetedKernels()
	e.start(rt)
	e.waitState(id, "running")
	rt.Disappear(kernel.String())
	e.waitState(id, "terminated")
	if r, u := e.occupied(agentAID()); r != 0 || u != 0 {
		t.Fatalf("agent reserved %d used %d, want 0 and 0", r, u)
	}
}

// A kernel the runtime never reports prepared ends its session in terminated after the wait
// timeout, and the history row of the failure has the reason.
func TestASessionThatNeverGetsPreparedFailsAfterTheWaitTimeout(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.AddAgent(agentAID(), e.GroupA, 8)
	id, kernel := e.AddSession(e.GroupA, "never prepared")
	rt := fake.NewTargetedKernels()
	rt.HoldPrepare("ImagePullBackOff")
	e.startWith(rt, sessionmachine.Options{WaitTimeout: time.Hour})
	// The wait timeout passes only after the wait reason is recorded, on a machine of any speed.
	e.waitUntil("the wait reason of the kernel", func() bool {
		var recorded bool
		if err := e.pool.QueryRow(t.Context(), `SELECT EXISTS (SELECT 1 FROM runtime_objects
			WHERE target_type = 'kernel' AND target_id = $1 AND observed->>'wait_reason' = 'ImagePullBackOff')`, kernel).Scan(&recorded); err != nil {
			t.Fatal(err)
		}
		return recorded
	})
	if _, err := e.pool.Exec(t.Context(), `UPDATE sessions SET state_changed_at = now() - interval '2 hours' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	e.waitState(id, "terminated")
	var code, message string
	err := e.pool.QueryRow(t.Context(), `SELECT error_code, message FROM transition_history
		WHERE target_type = 'session' AND target_id = $1 AND category = 'state' AND result = 'failure' AND phase = 'fail'
		ORDER BY created_at DESC, id DESC LIMIT 1`, id).Scan(&code, &message)
	if err != nil {
		t.Fatal(err)
	}
	if code != "prepare_timeout" || !strings.Contains(message, "ImagePullBackOff") {
		t.Fatalf("failure = %s %q, want prepare_timeout with the wait reason", code, message)
	}
}

// unreachable is a runtime no call reaches.
type unreachable struct{}

func (unreachable) PrepareKernel(context.Context, session.KernelRequest) (session.Reply, error) {
	return session.Reply{}, errors.New("unreachable")
}

func (unreachable) CreateKernel(context.Context, session.KernelRequest) (session.Reply, error) {
	return session.Reply{}, errors.New("unreachable")
}

func (unreachable) TerminateKernel(context.Context, session.KernelTarget) error {
	return errors.New("unreachable")
}

func (unreachable) ReleaseSession(context.Context, session.KernelTarget) error {
	return errors.New("unreachable")
}

func (unreachable) ConfirmAbsent(context.Context, []session.KernelTarget) ([]session.KernelAbsence, error) {
	return nil, errors.New("unreachable")
}

func (unreachable) Observe(context.Context, []session.KernelTarget) ([]session.KernelReport, error) {
	return nil, errors.New("unreachable")
}

// A forced termination reaches terminated while the runtime answers nothing.
func TestForceTerminateDoesNotWaitForTheRuntime(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.AddAgent(agentAID(), e.GroupA, 8)
	id, _ := e.AddSession(e.GroupA, "forced")
	e.start(unreachable{})
	e.waitState(id, "preparing")
	if r, _ := e.occupied(agentAID()); r != sessiontest.CPUPerSession {
		t.Fatalf("reserved before the force = %d, want %d", r, sessiontest.CPUPerSession)
	}
	e.setDesired(id, "terminated", true)
	e.waitState(id, "terminated")
	if r, u := e.occupied(agentAID()); r != 0 || u != 0 {
		t.Fatalf("agent reserved %d used %d, want 0 and 0", r, u)
	}
}

// slowCreate is the fake runtime whose create requests stay unanswered until the test ends
// them.
type slowCreate struct {
	fake.TargetedKernels
	asked, answer chan struct{}
	once          *sync.Once
}

func (s slowCreate) CreateKernel(ctx context.Context, r session.KernelRequest) (session.Reply, error) {
	s.once.Do(func() { close(s.asked) })
	select {
	case <-s.answer:
	case <-ctx.Done():
		return session.Reply{}, ctx.Err()
	}
	return s.TargetedKernels.CreateKernel(ctx, r)
}

// A forced termination reaches terminated while a create request of the kernel is still being
// handled.
func TestForceTerminateDoesNotWaitForACreateRequest(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.AddAgent(agentAID(), e.GroupA, 8)
	id, _ := e.AddSession(e.GroupA, "forced in creating")
	rt := slowCreate{TargetedKernels: fake.NewTargetedKernels(), asked: make(chan struct{}), answer: make(chan struct{}), once: &sync.Once{}}
	e.start(rt)
	select {
	case <-rt.asked:
	case <-time.After(waitFor):
		t.Fatal("no create request")
	}
	e.setDesired(id, "terminated", true)
	e.waitState(id, "terminated")
	if r, u := e.occupied(agentAID()); r != 0 || u != 0 {
		t.Fatalf("agent reserved %d used %d, want 0 and 0", r, u)
	}
	close(rt.answer)
}

// A worker that stops after it sent the create request of a kernel and starts again goes on to
// running with one kernel, one history row of each state and the quantity taken once. The
// request is idempotent: a repeat of it has no effect.
func TestARestartedWorkerContinuesWithoutDuplicatingTheKernel(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.AddAgent(agentAID(), e.GroupA, 8)
	id, kernel := e.AddSession(e.GroupA, "restart")
	rt := fake.NewTargetedKernels()
	stop := e.start(rt)
	e.waitUntil("the runtime to get the create request", func() bool { return rt.Creates(kernel.String()) > 0 })
	stop()
	e.start(rt)
	e.waitState(id, "running")
	if got := e.transitions(id); !equal(got, []string{"preparing", "creating", "running"}) {
		t.Fatalf("history = %v, want one row of each state", got)
	}
	if got := e.kernelCount(id); got != 1 {
		t.Fatalf("kernels = %d, want 1", got)
	}
	if r, u := e.occupied(agentAID()); r != 0 || u != sessiontest.CPUPerSession {
		t.Fatalf("agent reserved %d used %d, want 0 and %d", r, u, sessiontest.CPUPerSession)
	}
}
