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

// dependentEnv is an Env with a session that runs and a pending session that depends on it.
type dependentEnv struct {
	*sessiontest.Env
	dependency, session uuid.UUID
}

// dependent returns a dependentEnv with an agent.
func dependent(t *testing.T) dependentEnv {
	t.Helper()
	e := sessiontest.New(t, dbtest.New(t))
	e.AddAgent(agentA(), e.GroupA, 16)
	dependency, _ := e.AddSession(e.GroupA, "dependency")
	holding(t, e, dependency)
	session, _ := e.AddSession(e.GroupA, "dependent")
	dependOn(t, e, session, dependency)
	return dependentEnv{Env: e, dependency: dependency, session: session}
}

// dependOn makes the session depend on the other session.
func dependOn(t *testing.T, e *sessiontest.Env, session, dependency uuid.UUID) {
	t.Helper()
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `INSERT INTO session_dependencies (session_id, depends_on) VALUES (@p1, @p2)`, pgx.NamedArgs{"p1": session, "p2": dependency})
	})
}

// terminate ends the session with the result.
func terminate(t *testing.T, e *sessiontest.Env, session uuid.UUID, result string) {
	t.Helper()
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE sessions SET state = 'terminated', terminated_at = now(), result = @p2 WHERE id = @p1`, pgx.NamedArgs{"p1": session, "p2": result})
	})
}

func TestTheCandidatesLeaveOutASessionWhoseDependencyIsRunning(t *testing.T) {
	e := dependent(t)
	if got := candidates(t, newStore(t, e.Env)); len(got) != 0 {
		t.Fatalf("candidates = %v, want none", got)
	}
	if got := e.State(e.session); got != "pending" {
		t.Fatalf("state = %s, want pending", got)
	}
}

func TestASessionStartsOnceItsDependencySucceeded(t *testing.T) {
	e := dependent(t)
	terminate(t, e.Env, e.dependency, "success")
	s := newStore(t, e.Env)
	if got, want := candidates(t, s), []entity.SessionID{sid(e.session)}; !slices.Equal(got, want) {
		t.Fatalf("candidates = %v, want %v", got, want)
	}
	if out := schedule(t, s, e.session); !moved(out, e.session) {
		t.Fatalf("outcome = %+v, want the session placed", out)
	}
}

// One of two dependencies ended without success, so the session waits though the other
// succeeded.
func TestAFailedDependencyKeepsASessionPending(t *testing.T) {
	for _, result := range []string{"failure", "undefined"} {
		t.Run(result, func(t *testing.T) {
			e := dependent(t)
			other, _ := e.AddSession(e.GroupA, "other dependency")
			dependOn(t, e.Env, e.session, other)
			terminate(t, e.Env, e.dependency, "success")
			terminate(t, e.Env, other, result)
			s := newStore(t, e.Env)
			if got := candidates(t, s); len(got) != 0 {
				t.Fatalf("candidates = %v, want none", got)
			}
			if out := schedule(t, s, e.session); len(out.Moved) != 0 || len(out.Waiting) != 0 {
				t.Fatalf("outcome = %+v, want nothing moved or waiting", out)
			}
		})
	}
}

// Sessions that wait for a dependency, more than the limit and first in order, do not keep the
// session behind them out of the candidates.
func TestSessionsWaitingForADependencyDoNotFillTheCandidates(t *testing.T) {
	e := dependent(t)
	for _, name := range []string{"second", "third"} {
		waiting, _ := e.AddSession(e.GroupA, name)
		dependOn(t, e.Env, waiting, e.dependency)
	}
	other, _ := e.AddSession(e.GroupA, "other")
	if got, want := page(t, newStore(t, e.Env), 2), []entity.SessionID{sid(other)}; !slices.Equal(got, want) {
		t.Fatalf("candidates = %v, want %v", got, want)
	}
}

// A session that Apply receives without being a candidate is not placed while its dependency
// runs.
func TestApplyDoesNotPlaceASessionWhoseDependencyIsRunning(t *testing.T) {
	e := dependent(t)
	if out := schedule(t, newStore(t, e.Env), e.session); len(out.Moved) != 0 || len(out.Waiting) != 0 {
		t.Fatalf("outcome = %+v, want nothing moved or waiting", out)
	}
	if got := e.State(e.session); got != "pending" {
		t.Fatalf("state = %s, want pending", got)
	}
}
