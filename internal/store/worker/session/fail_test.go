package workersession_test

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/worker/session/sessiontest"
)

func failTransition(t *testing.T, from session.State) session.Transition {
	t.Helper()
	return transitionOf(t, session.PhaseFail, from)
}

func transitionOf(t *testing.T, phase string, from session.State) session.Transition {
	t.Helper()
	for _, tr := range session.Transitions() {
		if tr.Phase == phase && tr.From == from {
			return tr
		}
	}
	t.Fatalf("no %s transition from %s", phase, from)
	return session.Transition{}
}

func setKernelState(e *sessiontest.Env, kernel uuid.UUID, state string) {
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE kernels SET state = @state, agent_id = @agent WHERE id = @id`, pgx.NamedArgs{"id": kernel, "state": state, "agent": agentA()})
	})
}

// stay is a session and its kernel in state for the age.
type stay struct {
	session, kernel uuid.UUID
	state           string
	age             time.Duration
}

// waiting makes the session stay in state for the age, with its kernel in the same state on an agent.
func waiting(t *testing.T, e *sessiontest.Env, w stay) {
	t.Helper()
	id, kernel, state, age := w.session, w.kernel, w.state, w.age
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE sessions SET state = @state, state_changed_at = now() - @age::float8 * interval '1 second' WHERE id = @id`,
			pgx.NamedArgs{"id": id, "state": state, "age": age.Seconds()})
		e.Exec(tx, `UPDATE kernels SET state = @state, agent_id = @agent WHERE id = @id`, pgx.NamedArgs{"id": kernel, "state": state, "agent": agentA()})
	})
}

func failureOf(t *testing.T, e *sessiontest.Env, id uuid.UUID) (code, message string) {
	t.Helper()
	err := e.Pool.QueryRow(t.Context(), `SELECT error_code, message FROM transition_history
		WHERE target_type = 'session' AND target_id = $1 AND category = 'state' AND result = 'failure' AND phase = 'fail'
		ORDER BY created_at DESC, id DESC LIMIT 1`, id).Scan(&code, &message)
	if err != nil {
		t.Fatal(err)
	}
	return code, message
}

// A session in creating for longer than the wait timeout is a candidate of fail, and it fails
// with start_timeout and the wait reason of its kernel.
func TestASessionCreatingPastTheWaitTimeoutFailsWithStartTimeout(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	id, kernel := e.AddSession(e.GroupA, "slow start")
	waiting(t, e, stay{session: id, kernel: kernel, state: "creating", age: time.Hour})
	e.Observe(kernel, "absent", `{"wait_reason": "CreateContainerConfigError"}`)
	s := newStore(t, e)
	tr := failTransition(t, session.StateCreating)
	got, err := s.Candidates(t.Context(), tr, session.Scan{Base: time.Second, Maximum: time.Minute, Limit: 10, WaitTimeout: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != sid(id) {
		t.Fatalf("candidates = %v, want the session", got)
	}
	out, err := s.Apply(workerCtx(t), tr, []entity.SessionID{sid(id)}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Moved) != 1 || e.State(id) != "terminating" {
		t.Fatalf("moved %v, state %s, want the session terminating", out.Moved, e.State(id))
	}
	if code, message := failureOf(t, e, id); code != "start_timeout" || !strings.Contains(message, "CreateContainerConfigError") {
		t.Fatalf("failure = %s %q, want start_timeout with the wait reason", code, message)
	}
}

// A session that has stayed less than the timeout is no candidate.
func TestASessionWithinTheWaitTimeoutDoesNotFail(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	id, kernel := e.AddSession(e.GroupA, "fresh")
	waiting(t, e, stay{session: id, kernel: kernel, state: "creating", age: time.Second})
	s := newStore(t, e)
	tr := failTransition(t, session.StateCreating)
	got, err := s.Candidates(t.Context(), tr, session.Scan{Base: time.Second, Maximum: time.Minute, Limit: 10, WaitTimeout: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("candidates = %v, want none", got)
	}
}

// A zero wait timeout turns the timeout off: the old session is neither a candidate nor moved.
func TestAZeroWaitTimeoutTurnsTheCheckOff(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	id, kernel := e.AddSession(e.GroupA, "old")
	waiting(t, e, stay{session: id, kernel: kernel, state: "preparing", age: 24 * time.Hour})
	s := newStore(t, e)
	tr := failTransition(t, session.StatePreparing)
	got, err := s.Candidates(t.Context(), tr, session.Scan{Base: time.Second, Maximum: time.Minute, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("candidates = %v, want none", got)
	}
	out, err := s.Apply(workerCtx(t), tr, []entity.SessionID{sid(id)}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Moved) != 0 || e.State(id) != "preparing" {
		t.Fatalf("moved %v, state %s, want nothing moved", out.Moved, e.State(id))
	}
}

// An absent report with a wait reason in creating is no failure: no kernel transition from
// creating and no fail of the session has the kernel or the session as a candidate.
func TestAnAbsentKernelWithAWaitReasonInCreatingCausesNoTransition(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	id, kernel := e.AddSession(e.GroupA, "waits")
	waiting(t, e, stay{session: id, kernel: kernel, state: "creating", age: time.Second})
	e.Observe(kernel, "absent", `{"wait_reason": "ImagePullBackOff"}`)
	s := newStore(t, e)
	for _, tr := range session.Transitions() {
		if tr.From != session.StateCreating || tr.Desired != session.DesiredRunning {
			continue
		}
		got, err := s.Candidates(t.Context(), tr, session.Scan{Base: time.Second, Maximum: time.Minute, Limit: 10, WaitTimeout: time.Hour})
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 0 {
			t.Fatalf("%s: candidates = %v, want none", tr.Phase, got)
		}
	}
	for _, tr := range session.KernelTransitions() {
		if tr.From != session.KernelCreating {
			continue
		}
		got, err := s.KernelCandidates(t.Context(), tr, session.Scan{Base: time.Second, Maximum: time.Minute, Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 0 {
			t.Fatalf("kernel %s: candidates = %v, want none", tr.Phase, got)
		}
	}
	if e.State(id) != "creating" || e.KernelState(kernel) != "creating" {
		t.Fatalf("states = %s, %s, want creating", e.State(id), e.KernelState(kernel))
	}
}

// A session past the wait timeout whose current kernels are all in the next state is no
// candidate of fail and is not failed; it advances.
func TestASessionWithEveryKernelReadyPastTheWaitTimeoutAdvances(t *testing.T) {
	for _, c := range []struct {
		from          session.State
		kernel, phase string
		to            string
	}{
		{from: session.StatePreparing, kernel: "prepared", phase: session.PhaseCreate, to: "creating"},
		{from: session.StateCreating, kernel: "running", phase: session.PhaseRun, to: "running"},
	} {
		t.Run(string(c.from), func(t *testing.T) {
			e := sessiontest.New(t, dbtest.New(t))
			id, kernel := e.AddSession(e.GroupA, "slow but ready")
			waiting(t, e, stay{session: id, kernel: kernel, state: string(c.from), age: time.Hour})
			setKernelState(e, kernel, c.kernel)
			s := newStore(t, e)
			scan := session.Scan{Base: time.Second, Maximum: time.Minute, Limit: 10, WaitTimeout: time.Minute}
			fail := failTransition(t, c.from)
			got, err := s.Candidates(t.Context(), fail, scan)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 0 {
				t.Fatalf("fail candidates = %v, want none", got)
			}
			out, err := s.Apply(workerCtx(t), fail, []entity.SessionID{sid(id)}, time.Minute)
			if err != nil {
				t.Fatal(err)
			}
			if len(out.Moved) != 0 || e.State(id) != string(c.from) {
				t.Fatalf("moved %v, state %s, want nothing moved", out.Moved, e.State(id))
			}
			advance := transitionOf(t, c.phase, c.from)
			got, err = s.Candidates(t.Context(), advance, scan)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 1 || got[0] != sid(id) {
				t.Fatalf("%s candidates = %v, want the session", c.phase, got)
			}
			out, err = s.Apply(workerCtx(t), advance, []entity.SessionID{sid(id)}, time.Minute)
			if err != nil {
				t.Fatal(err)
			}
			if len(out.Moved) != 1 || e.State(id) != c.to {
				t.Fatalf("moved %v, state %s, want %s", out.Moved, e.State(id), c.to)
			}
		})
	}
}

// A session past the wait timeout with one kernel not in the next state still fails.
func TestASessionWithAKernelNotReadyPastTheWaitTimeoutFails(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	id, kernel := e.AddSession(e.GroupA, "half ready")
	waiting(t, e, stay{session: id, kernel: kernel, state: "creating", age: time.Hour})
	setKernelState(e, kernel, "running")
	setKernelState(e, e.AddKernel(id, 2), "creating")
	s := newStore(t, e)
	tr := failTransition(t, session.StateCreating)
	got, err := s.Candidates(t.Context(), tr, session.Scan{Base: time.Second, Maximum: time.Minute, Limit: 10, WaitTimeout: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != sid(id) {
		t.Fatalf("candidates = %v, want the session", got)
	}
	out, err := s.Apply(workerCtx(t), tr, []entity.SessionID{sid(id)}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Moved) != 1 || e.State(id) != "terminating" {
		t.Fatalf("moved %v, state %s, want the session terminating", out.Moved, e.State(id))
	}
}

// A kernel reported failed fails the session even when every kernel is in the next state.
func TestASessionWithAFailedKernelFailsThoughEveryKernelIsReady(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	id, kernel := e.AddSession(e.GroupA, "ready then failed")
	waiting(t, e, stay{session: id, kernel: kernel, state: "creating", age: time.Hour})
	setKernelState(e, kernel, "running")
	e.Observe(kernel, "failed", `{"message": "exec format error"}`)
	s := newStore(t, e)
	tr := failTransition(t, session.StateCreating)
	got, err := s.Candidates(t.Context(), tr, session.Scan{Base: time.Second, Maximum: time.Minute, Limit: 10, WaitTimeout: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != sid(id) {
		t.Fatalf("candidates = %v, want the session", got)
	}
	out, err := s.Apply(workerCtx(t), tr, []entity.SessionID{sid(id)}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Moved) != 1 || e.State(id) != "terminating" {
		t.Fatalf("moved %v, state %s, want the session terminating", out.Moved, e.State(id))
	}
	if code, message := failureOf(t, e, id); code != "runtime_failed" || message != "exec format error" {
		t.Fatalf("failure = %s %q, want runtime_failed with the message of the runtime", code, message)
	}
}

// A candidate whose kernels all become ready before the apply is not failed.
func TestAKernelReadyAfterTheCandidateScanIsNotFailedByTheApply(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	id, kernel := e.AddSession(e.GroupA, "ready just in time")
	waiting(t, e, stay{session: id, kernel: kernel, state: "creating", age: time.Hour})
	s := newStore(t, e)
	tr := failTransition(t, session.StateCreating)
	got, err := s.Candidates(t.Context(), tr, session.Scan{Base: time.Second, Maximum: time.Minute, Limit: 10, WaitTimeout: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("candidates = %v, want the session", got)
	}
	setKernelState(e, kernel, "running")
	out, err := s.Apply(workerCtx(t), tr, got, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Moved) != 0 || e.State(id) != "creating" {
		t.Fatalf("moved %v, state %s, want nothing moved", out.Moved, e.State(id))
	}
}

// A session past the wait timeout with no current kernel fails: an empty set of kernels is not
// every kernel ready.
func TestASessionWithNoCurrentKernelPastTheWaitTimeoutFails(t *testing.T) {
	for _, from := range []session.State{session.StatePreparing, session.StateCreating} {
		t.Run(string(from), func(t *testing.T) {
			e := sessiontest.New(t, dbtest.New(t))
			id, kernel := e.AddSession(e.GroupA, "no current kernel")
			waiting(t, e, stay{session: id, kernel: kernel, state: string(from), age: time.Hour})
			e.Tx(func(tx pgx.Tx) {
				e.Exec(tx, `UPDATE kernels SET is_current = false WHERE id = @id`, pgx.NamedArgs{"id": kernel})
			})
			s := newStore(t, e)
			tr := failTransition(t, from)
			got, err := s.Candidates(t.Context(), tr, session.Scan{Base: time.Second, Maximum: time.Minute, Limit: 10, WaitTimeout: time.Minute})
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 1 || got[0] != sid(id) {
				t.Fatalf("candidates = %v, want the session", got)
			}
			out, err := s.Apply(workerCtx(t), tr, []entity.SessionID{sid(id)}, time.Minute)
			if err != nil {
				t.Fatal(err)
			}
			if len(out.Moved) != 1 || e.State(id) != "terminating" {
				t.Fatalf("moved %v, state %s, want the session terminating", out.Moved, e.State(id))
			}
		})
	}
}
