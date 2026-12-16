package workersession_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
	workersession "github.com/lablup/backend.ai/internal/store/worker/session"
	"github.com/lablup/backend.ai/internal/store/worker/session/sessiontest"
)

func agentA() uuid.UUID { return uuid.MustParse("00000000-0000-7000-8000-00000000000a") }

func agentB() uuid.UUID { return uuid.MustParse("00000000-0000-7000-8000-00000000000b") }

func newStore(t *testing.T, e *sessiontest.Env) *workersession.Store {
	t.Helper()
	wake, err := wakeup.New(e.Pool, wakeup.Options{})
	if err != nil {
		t.Fatal(err)
	}
	s, err := workersession.New(e.Pool, wake)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func workerCtx(t *testing.T) context.Context {
	t.Helper()
	return requestctx.WithActor(t.Context(), requestctx.WorkerActor())
}

func scheduleTransition(t *testing.T) session.Transition {
	t.Helper()
	for _, tr := range session.Transitions() {
		if tr.Phase == session.PhaseSchedule && tr.From == session.StatePending {
			return tr
		}
	}
	t.Fatal("no schedule transition from pending")
	return session.Transition{}
}

func sid(id uuid.UUID) entity.SessionID { return entity.NewID[entity.SessionKind](id) }

// schedule applies the schedule transition to the sessions as one batch.
func schedule(t *testing.T, s *workersession.Store, ids ...uuid.UUID) session.Outcome {
	t.Helper()
	list := make([]entity.SessionID, 0, len(ids))
	for _, id := range ids {
		list = append(list, sid(id))
	}
	out, err := s.Apply(workerCtx(t), scheduleTransition(t), list)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	return out
}

func moved(out session.Outcome, ids ...uuid.UUID) bool {
	if len(out.Moved) != len(ids) {
		return false
	}
	for i, id := range ids {
		if out.Moved[i] != sid(id) {
			return false
		}
	}
	return true
}

// Two sessions of one batch that ask more than the agent has: one is placed and the other waits,
// and the agent has the quantity of one reserved.
func TestABatchDoesNotGoPastTheCapacityOfAnAgent(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	e.AddAgent(agentA(), e.GroupA, 3)
	a, _ := e.AddSession(e.GroupA, "a")
	b, _ := e.AddSession(e.GroupA, "b")
	out := schedule(t, newStore(t, e), a, b)
	if !moved(out, a) || len(out.Waiting) != 1 || out.Waiting[0] != sid(b) {
		t.Fatalf("outcome = %+v, want a placed and b waiting", out)
	}
	if r, _ := e.Occupied(agentA()); r != sessiontest.CPUPerSession {
		t.Fatalf("reserved = %d, want %d", r, sessiontest.CPUPerSession)
	}
	if got := e.State(b); got != "pending" {
		t.Fatalf("state of the waiting session = %s, want pending", got)
	}
}

// A user with a limit of one concurrent session has one of two sessions of a batch placed.
func TestTheLimitOfAUserCountsTheSessionsOfTheSameBatch(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	e.AddAgent(agentA(), e.GroupA, 16)
	e.LimitUser(e.GroupA, 1)
	a, _ := e.AddSession(e.GroupA, "a")
	b, _ := e.AddSession(e.GroupA, "b")
	if out := schedule(t, newStore(t, e), a, b); !moved(out, a) || len(out.Waiting) != 1 {
		t.Fatalf("outcome = %+v, want one placed and one waiting", out)
	}
}

// The policy of the project, which counts every resource group, stops a second session in the
// other group.
func TestTheProjectPolicyCountsEveryResourceGroup(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	e.SetupProject(uuid.NullUUID{}, sessiontest.Valid(e.Policy(1)))
	e.AddAgent(agentA(), e.GroupA, 16)
	e.AddAgent(agentB(), e.GroupB, 16)
	a, _ := e.AddSession(e.GroupA, "a")
	b, _ := e.AddSession(e.GroupB, "b")
	if out := schedule(t, newStore(t, e), a, b); !moved(out, a) || len(out.Waiting) != 1 {
		t.Fatalf("outcome = %+v, want one placed and one waiting", out)
	}
}

// The policy of the domain in one resource group stops a second session there and leaves the other
// group alone.
func TestTheDomainPolicyOfAResourceGroupLimitsThatGroupOnly(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	e.SetupProject(uuid.NullUUID{}, uuid.NullUUID{})
	e.LimitDomain(e.GroupA, 1)
	e.AddAgent(agentA(), e.GroupA, 16)
	e.AddAgent(agentB(), e.GroupB, 16)
	a1, _ := e.AddSession(e.GroupA, "a1")
	a2, _ := e.AddSession(e.GroupA, "a2")
	b, _ := e.AddSession(e.GroupB, "b")
	out := schedule(t, newStore(t, e), a1, a2, b)
	if !moved(out, a1, b) || len(out.Waiting) != 1 || out.Waiting[0] != sid(a2) {
		t.Fatalf("outcome = %+v, want a1 and b placed and a2 waiting", out)
	}
}

// A policy of every resource group and a policy of one group apply together: the user may have
// one session in group A, and the project at most two sessions in all.
func TestAPolicyOfEveryGroupAndAPolicyOfOneGroupApplyTogether(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	e.SetupProject(uuid.NullUUID{}, sessiontest.Valid(e.Policy(2)))
	e.LimitUser(e.GroupA, 1)
	e.AddAgent(agentA(), e.GroupA, 16)
	e.AddAgent(agentB(), e.GroupB, 16)
	a1, _ := e.AddSession(e.GroupA, "a1")
	a2, _ := e.AddSession(e.GroupA, "a2")
	b1, _ := e.AddSession(e.GroupB, "b1")
	b2, _ := e.AddSession(e.GroupB, "b2")
	out := schedule(t, newStore(t, e), a1, a2, b1, b2)
	if !moved(out, a1, b1) || len(out.Waiting) != 2 {
		t.Fatalf("outcome = %+v, want a1 and b1 placed, a2 and b2 waiting", out)
	}
}

// The candidates leave out a session that must wait: its owner is at the limit, or its resource
// group has no schedulable agent. A session that can be placed stays.
func TestTheCandidatesLeaveOutSessionsThatMustWait(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	e.AddAgent(agentA(), e.GroupA, 16)
	e.LimitUser(e.GroupA, 1)
	running, _ := e.AddSession(e.GroupA, "running")
	if _, err := e.Pool.Exec(t.Context(), `UPDATE sessions SET state = 'running' WHERE id = $1`, running); err != nil {
		t.Fatal(err)
	}
	e.AddSession(e.GroupA, "at the limit")
	e.AddSession(e.GroupB, "no agent")
	got, err := newStore(t, e).Candidates(t.Context(), scheduleTransition(t), session.Scan{Base: time.Second, Maximum: time.Minute, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("candidates = %v, want none", got)
	}
	e.AddAgent(agentB(), e.GroupB, 16)
	got, err = newStore(t, e).Candidates(t.Context(), scheduleTransition(t), session.Scan{Base: time.Second, Maximum: time.Minute, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("candidates = %v, want the session of the group that has an agent now", got)
	}
}

// An agent that is not alive is not chosen.
func TestADeadAgentIsNotChosen(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	e.AddAgent(agentA(), e.GroupA, 16)
	if _, err := e.Pool.Exec(t.Context(), `UPDATE runtime_objects SET observed_state = 'lost' WHERE target_type = 'agent' AND target_id = $1`, agentA()); err != nil {
		t.Fatal(err)
	}
	a, _ := e.AddSession(e.GroupA, "a")
	if out := schedule(t, newStore(t, e), a); len(out.Moved) != 0 || len(out.Waiting) != 1 {
		t.Fatalf("outcome = %+v, want the session to wait", out)
	}
}

// An agent of another architecture than the image is not chosen.
func TestAnAgentOfAnotherArchitectureIsNotChosen(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	e.AddAgent(agentA(), e.GroupA, 16)
	a, _ := e.AddSession(e.GroupA, "a")
	if _, err := e.Pool.Exec(t.Context(), `UPDATE kernel_groups SET architecture = 'aarch64' WHERE session_id = $1`, a); err != nil {
		t.Fatal(err)
	}
	if out := schedule(t, newStore(t, e), a); len(out.Moved) != 0 || len(out.Waiting) != 1 {
		t.Fatalf("outcome = %+v, want the session to wait", out)
	}
}
