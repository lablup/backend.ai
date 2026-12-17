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
	for _, tr := range session.Transitions() {
		if tr.Phase == session.PhaseFail && tr.From == from {
			return tr
		}
	}
	t.Fatalf("no fail transition from %s", from)
	return session.Transition{}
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
