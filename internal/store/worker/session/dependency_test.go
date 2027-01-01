package workersession_test

import (
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/store/worker/session/sessiontest"
)

// dependent returns an Env with an agent, a running session and a pending session that depends
// on it.
func dependent(t *testing.T) (e *sessiontest.Env, dependency, session uuid.UUID) {
	t.Helper()
	e = sessiontest.New(t, dbtest.New(t))
	e.AddAgent(agentA(), e.GroupA, 16)
	dependency, _ = e.AddSession(e.GroupA, "dependency")
	holding(t, e, dependency)
	session, _ = e.AddSession(e.GroupA, "dependent")
	dependOn(t, e, session, dependency)
	return e, dependency, session
}

// dependOn makes the session depend on the other session.
func dependOn(t *testing.T, e *sessiontest.Env, session, dependency uuid.UUID) {
	t.Helper()
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `INSERT INTO session_dependencies (session_id, depends_on) VALUES (@p1, @p2)`, pgx.NamedArgs{"p1": session, "p2": dependency})
	})
}

// setResult sets the state and the result of the session.
func setResult(t *testing.T, e *sessiontest.Env, session uuid.UUID, state, result string) {
	t.Helper()
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE sessions SET state = @p2, result = @p3 WHERE id = @p1`, pgx.NamedArgs{"p1": session, "p2": state, "p3": result})
	})
}

func TestTheCandidatesLeaveOutASessionWhoseDependencyIsRunning(t *testing.T) {
	e, _, session := dependent(t)
	if got := candidates(t, newStore(t, e)); len(got) != 0 {
		t.Fatalf("candidates = %v, want none", got)
	}
	if got := e.State(session); got != "pending" {
		t.Fatalf("state = %s, want pending", got)
	}
}

func TestASessionStartsOnceItsDependencySucceeded(t *testing.T) {
	e, dependency, session := dependent(t)
	setResult(t, e, dependency, "terminated", "success")
	s := newStore(t, e)
	if got, want := candidates(t, s), []entity.SessionID{sid(session)}; !slices.Equal(got, want) {
		t.Fatalf("candidates = %v, want %v", got, want)
	}
	if out := schedule(t, s, session); !moved(out, session) {
		t.Fatalf("outcome = %+v, want the session placed", out)
	}
}

// One of two dependencies ended in failure, so the session waits though the other succeeded.
func TestAFailedDependencyKeepsASessionPending(t *testing.T) {
	e, dependency, session := dependent(t)
	failed, _ := e.AddSession(e.GroupA, "failed")
	dependOn(t, e, session, failed)
	setResult(t, e, dependency, "terminated", "success")
	setResult(t, e, failed, "terminated", "failure")
	s := newStore(t, e)
	if got := candidates(t, s); len(got) != 0 {
		t.Fatalf("candidates = %v, want none", got)
	}
	if out := schedule(t, s, session); len(out.Moved) != 0 || len(out.Waiting) != 0 {
		t.Fatalf("outcome = %+v, want nothing moved or waiting", out)
	}
}

// Sessions that wait for a dependency, more than the limit and first in order, do not keep the
// session behind them out of the candidates.
func TestSessionsWaitingForADependencyDoNotFillTheCandidates(t *testing.T) {
	e, dependency, _ := dependent(t)
	for _, name := range []string{"second", "third"} {
		waiting, _ := e.AddSession(e.GroupA, name)
		dependOn(t, e, waiting, dependency)
	}
	other, _ := e.AddSession(e.GroupA, "other")
	if got, want := page(t, newStore(t, e), 2), []entity.SessionID{sid(other)}; !slices.Equal(got, want) {
		t.Fatalf("candidates = %v, want %v", got, want)
	}
}

// A session that Apply receives without being a candidate is not placed while its dependency
// runs.
func TestApplyDoesNotPlaceASessionWhoseDependencyIsRunning(t *testing.T) {
	e, _, session := dependent(t)
	if out := schedule(t, newStore(t, e), session); len(out.Moved) != 0 || len(out.Waiting) != 0 {
		t.Fatalf("outcome = %+v, want nothing moved or waiting", out)
	}
	if got := e.State(session); got != "pending" {
		t.Fatalf("state = %s, want pending", got)
	}
}
