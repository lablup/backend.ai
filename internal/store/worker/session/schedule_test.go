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
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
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
	secrets, err := secretcol.Config{}.Pool()
	if err != nil {
		t.Fatal(err)
	}
	s, err := workersession.New(e.Pool, wake, secrets, workersession.Options{})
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
	out, err := s.Apply(workerCtx(t), scheduleTransition(t), list, 0)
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

func candidates(t *testing.T, s *workersession.Store) []entity.SessionID {
	t.Helper()
	got, err := s.Candidates(t.Context(), scheduleTransition(t), session.Scan{Base: time.Second, Maximum: time.Minute, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// holding makes the session of the user hold resources, so it counts against the limits.
func holding(t *testing.T, e *sessiontest.Env, id uuid.UUID) {
	t.Helper()
	if _, err := e.Pool.Exec(t.Context(), `UPDATE sessions SET state = 'running' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
}

// The candidates leave out a session whose owner is at the limit.
func TestTheCandidatesLeaveOutASessionWhoseUserIsAtTheLimit(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	e.AddAgent(agentA(), e.GroupA, 16)
	e.LimitUser(e.GroupA, 1)
	running, _ := e.AddSession(e.GroupA, "running")
	holding(t, e, running)
	e.AddSession(e.GroupA, "at the limit")
	if got := candidates(t, newStore(t, e)); len(got) != 0 {
		t.Fatalf("candidates = %v, want none", got)
	}
}

// The candidates leave out a session whose project is at the limit of every resource group while
// its user and domain have no limit.
func TestTheCandidatesLeaveOutASessionWhoseProjectIsAtTheLimit(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	e.SetupProject(uuid.NullUUID{}, sessiontest.Valid(e.Policy(1)))
	e.AddAgent(agentA(), e.GroupA, 16)
	e.AddAgent(agentB(), e.GroupB, 16)
	running, _ := e.AddSession(e.GroupA, "running")
	holding(t, e, running)
	e.AddSession(e.GroupB, "waits")
	if got := candidates(t, newStore(t, e)); len(got) != 0 {
		t.Fatalf("candidates = %v, want none: the project is full", got)
	}
}

// The candidates leave out a session whose domain is at the limit of every resource group while
// its user and project have no limit.
func TestTheCandidatesLeaveOutASessionWhoseDomainIsAtTheLimit(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	e.SetupProject(sessiontest.Valid(e.Policy(1)), uuid.NullUUID{})
	e.AddAgent(agentA(), e.GroupA, 16)
	e.AddAgent(agentB(), e.GroupB, 16)
	running, _ := e.AddSession(e.GroupA, "running")
	holding(t, e, running)
	e.AddSession(e.GroupB, "waits")
	if got := candidates(t, newStore(t, e)); len(got) != 0 {
		t.Fatalf("candidates = %v, want none: the domain is full", got)
	}
}

// The limit of the project in one resource group leaves the other group alone.
func TestTheCandidatesLeaveOutASessionWhoseProjectGroupIsAtTheLimit(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	e.LimitProject(e.GroupA, 1)
	e.AddAgent(agentA(), e.GroupA, 16)
	e.AddAgent(agentB(), e.GroupB, 16)
	running, _ := e.AddSession(e.GroupA, "running")
	holding(t, e, running)
	e.AddSession(e.GroupA, "waits")
	other, _ := e.AddSession(e.GroupB, "other group")
	if got := candidates(t, newStore(t, e)); len(got) != 1 || got[0] != sid(other) {
		t.Fatalf("candidates = %v, want only the session of the other group", got)
	}
}

// The policy of the user for every resource group stops a session in another group.
func TestTheCandidatesLeaveOutASessionWhoseUserPolicyCoversEveryGroup(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	e.SetUserPolicy(e.Policy(1))
	e.AddAgent(agentA(), e.GroupA, 16)
	e.AddAgent(agentB(), e.GroupB, 16)
	running, _ := e.AddSession(e.GroupA, "running")
	holding(t, e, running)
	e.AddSession(e.GroupB, "waits")
	if got := candidates(t, newStore(t, e)); len(got) != 0 {
		t.Fatalf("candidates = %v, want none: the user is full", got)
	}
}

func TestTheCandidatesLeaveOutASessionWhoseDomainGroupIsAtTheLimit(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	e.SetupProject(uuid.NullUUID{}, uuid.NullUUID{})
	e.LimitDomain(e.GroupA, 1)
	e.AddAgent(agentA(), e.GroupA, 16)
	e.AddAgent(agentB(), e.GroupB, 16)
	running, _ := e.AddSession(e.GroupA, "running")
	holding(t, e, running)
	e.AddSession(e.GroupA, "waits")
	other, _ := e.AddSession(e.GroupB, "other group")
	if got := candidates(t, newStore(t, e)); len(got) != 1 || got[0] != sid(other) {
		t.Fatalf("candidates = %v, want only the session of the other group", got)
	}
}

// The candidates leave out a session whose resource group has no schedulable agent, and one whose
// agents are not alive.
func TestTheCandidatesLeaveOutASessionWithoutAnAliveAgent(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	e.AddAgent(agentA(), e.GroupA, 16)
	alive, _ := e.AddSession(e.GroupA, "dead agent")
	e.AddSession(e.GroupB, "no agent")
	s := newStore(t, e)
	if got := candidates(t, s); len(got) != 1 || got[0] != sid(alive) {
		t.Fatalf("candidates = %v, want only the session of the group with an alive agent", got)
	}
	if _, err := e.Pool.Exec(t.Context(), `UPDATE runtime_objects SET observed_state = 'lost' WHERE target_type = 'agent'`); err != nil {
		t.Fatal(err)
	}
	if got := candidates(t, s); len(got) != 0 {
		t.Fatalf("candidates = %v, want none", got)
	}
}

// A single-node session whose kernels ask more than any alive agent has left waits outside the
// candidates.
func TestTheCandidatesLeaveOutASingleNodeSessionThatNoAgentCanTake(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	e.AddAgent(agentA(), e.GroupA, 3)
	a, _ := e.AddSession(e.GroupA, "a")
	e.AddKernel(a, 2)
	s := newStore(t, e)
	if got := candidates(t, s); len(got) != 0 {
		t.Fatalf("candidates = %v, want none: the two kernels ask 4 of 3", got)
	}
	e.SetClusterMode(a, "multi-node")
	if got := candidates(t, s); len(got) != 1 {
		t.Fatalf("candidates = %v, want the multi-node session", got)
	}
}

// A request of 0 for a slot the agent does not have does not stop the placement.
func TestAZeroRequestOfASlotTheAgentLacksDoesNotBlockTheSession(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	e.AddAgent(agentA(), e.GroupA, 16)
	a, k := e.AddSession(e.GroupA, "a")
	e.Ask(k, e.NewSlot("gpu"), 0)
	if out := schedule(t, newStore(t, e), a); !moved(out, a) {
		t.Fatalf("outcome = %+v, want the session placed", out)
	}
}

// A single-node session of two kernels that ask two slots reserves the sum of each slot on the
// one agent.
func TestASingleNodeSessionReservesEverySlotOfEveryKernel(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	mem := e.NewSlot("mem")
	e.AddAgent(agentA(), e.GroupA, 4)
	e.GiveCapacity(agentA(), mem, 2)
	a, k1 := e.AddSession(e.GroupA, "a")
	k2 := e.AddKernel(a, 2)
	e.Ask(k1, mem, 1)
	e.Ask(k2, mem, 1)
	if out := schedule(t, newStore(t, e), a); !moved(out, a) {
		t.Fatalf("outcome = %+v, want the session placed", out)
	}
	if got := e.OccupiedOf(agentA(), e.Slot); got != 2*sessiontest.CPUPerSession {
		t.Fatalf("reserved cpu = %d, want %d", got, 2*sessiontest.CPUPerSession)
	}
	if got := e.OccupiedOf(agentA(), mem); got != 2 {
		t.Fatalf("reserved mem = %d, want 2", got)
	}
}

// A multi-node session whose second kernel finds no room is rolled back whole: the first kernel's
// reservation is released and the session waits.
func TestAMultiNodeSessionWhoseSecondKernelHasNoRoomIsRolledBack(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	e.AddAgent(agentA(), e.GroupA, sessiontest.CPUPerSession)
	a, k1 := e.AddSession(e.GroupA, "a")
	k2 := e.AddKernel(a, 2)
	e.SetClusterMode(a, "multi-node")
	out := schedule(t, newStore(t, e), a)
	if len(out.Moved) != 0 || len(out.Waiting) != 1 {
		t.Fatalf("outcome = %+v, want the session to wait", out)
	}
	if r, _ := e.Occupied(agentA()); r != 0 {
		t.Fatalf("reserved = %d, want 0 after the rollback", r)
	}
	if e.KernelState(k1) != "pending" || e.KernelState(k2) != "pending" || e.State(a) != "pending" {
		t.Fatal("the kernels and the session must stay pending")
	}
}

func runTransition(t *testing.T) session.KernelTransition {
	t.Helper()
	for _, tr := range session.KernelTransitions() {
		if tr.Phase == session.PhaseKernelRun {
			return tr
		}
	}
	t.Fatal("no run transition")
	return session.KernelTransition{}
}

// A kernel that the runtime reports running on an agent that does not exist, or whose agent is
// not an id, is recorded as failed and stays creating.
func TestAKernelOnAnUnknownAgentIsRecordedAsFailed(t *testing.T) {
	for name, body := range map[string]string{
		"unknown id": `{"agent_id": "00000000-0000-7000-8000-0000000000ff"}`,
		"not an id":  `{"agent_id": "not-an-id"}`,
	} {
		t.Run(name, func(t *testing.T) {
			e := sessiontest.New(t, dbtest.New(t))
			e.AddAgent(agentA(), e.GroupA, 16)
			_, k := e.AddSession(e.GroupA, "a")
			if _, err := e.Pool.Exec(t.Context(), `UPDATE kernels SET state = 'creating' WHERE id = $1`, k); err != nil {
				t.Fatal(err)
			}
			e.Observe(k, "running", body)
			out, err := newStore(t, e).ApplyKernel(workerCtx(t), runTransition(t), []entity.KernelID{entity.NewFieldID[entity.KernelKind](k)})
			if err != nil {
				t.Fatalf("ApplyKernel: %v", err)
			}
			if len(out.Moved) != 0 {
				t.Fatalf("moved = %v, want none", out.Moved)
			}
			if got := e.ObservedState(k); got != "failed" {
				t.Fatalf("observed state = %s, want failed", got)
			}
			if got := e.KernelState(k); got != "creating" {
				t.Fatalf("kernel state = %s, want creating", got)
			}
		})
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
