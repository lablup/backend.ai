package workersession_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
	workersession "github.com/lablup/backend.ai/internal/store/worker/session"
)

func page(t *testing.T, s *workersession.Store, limit int) []entity.SessionID {
	t.Helper()
	got, err := s.Candidates(t.Context(), scheduleTransition(t), session.Scan{Base: time.Second, Maximum: time.Minute, Limit: limit})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// dropParity takes the session of the fixture, which asks for no GPU, out of the candidates.
func (p *parity) dropParity() {
	p.e.T.Helper()
	p.e.Tx(func(tx pgx.Tx) {
		p.e.Exec(tx, `UPDATE sessions SET requested_starts_at = now() + interval '1 day' WHERE id = @p1`, pgx.NamedArgs{"p1": p.session})
	})
}

// waiting adds n sessions that ask for one device of the model.
func (p *parity) waiting(n int, model *uuid.UUID) []uuid.UUID {
	p.e.T.Helper()
	out := make([]uuid.UUID, n)
	for i := range out {
		out[i], _ = p.wholeSession(fmt.Sprintf("waiting-%d", i), 1, model)
	}
	return out
}

// Sessions that wait for their GPU, more than the limit and first in order, do not keep the
// sessions behind them out of the candidates.
func TestTheCandidatesLeaveOutSessionsWhoseGPUHasNoRoom(t *testing.T) {
	p := newParity(t)
	p.dropParity()
	h100, a100 := p.model("H100", gibibytes(80)), p.model("A100", gibibytes(40))
	p.gpuAgent(agentID(1), gpuDevice{model: &h100, gib: 80})
	p.gpuAgent(agentID(2), gpuDevice{model: &a100, gib: 40})
	store := newStore(t, p.e)
	holder, kernel := p.wholeSession("holder", 1, &h100)
	if got := schedule(t, store, holder); !moved(got, holder) {
		t.Fatalf("outcome = %+v, want the holder placed", got)
	}
	waiting := p.waiting(5, &h100)
	cpu, _ := p.e.AddSession(p.e.GroupA, "cpu")
	other, _ := p.wholeSession("a100", 1, &a100)

	got := page(t, store, 2)
	if want := []entity.SessionID{sid(cpu), sid(other)}; !slices.Equal(got, want) {
		t.Fatalf("candidates = %v, want %v", got, want)
	}
	if out := schedule(t, store, cpu, other); !moved(out, cpu, other) {
		t.Fatalf("outcome = %+v, want both placed", out)
	}

	// The H100 is free again: the waiting sessions are candidates in the order of their priority.
	p.e.Tx(func(tx pgx.Tx) {
		p.e.Exec(tx, `UPDATE resource_allocations SET freed_at = now() WHERE kernel_id = @p1`, pgx.NamedArgs{"p1": kernel})
		p.e.Exec(tx, `UPDATE agent_resources SET reserved = 0 WHERE agent_id = @p1`, pgx.NamedArgs{"p1": agentID(1)})
		p.e.Exec(tx, `UPDATE sessions SET tier = 5 WHERE id = @p1`, pgx.NamedArgs{"p1": waiting[3]})
	})
	if got, want := page(t, store, 2), []entity.SessionID{sid(waiting[3]), sid(waiting[0])}; !slices.Equal(got, want) {
		t.Errorf("candidates = %v, want %v", got, want)
	}
}

func TestTheCandidatesLeaveOutGPUSessionsWhenEveryAgentHasAnUnrecordedKernel(t *testing.T) {
	p := newParity(t)
	p.dropParity()
	p.gpuAgent(agentID(1), gpuDevice{gib: 80}, gpuDevice{gib: 80})
	old, kernel := p.wholeSession("old", 1, nil)
	holding(t, p.e, old)
	p.e.Tx(func(tx pgx.Tx) {
		p.e.Exec(tx, `UPDATE kernels SET agent_id = @p1, state = 'running' WHERE id = @p2`, pgx.NamedArgs{"p1": agentID(1), "p2": kernel})
		p.e.Exec(tx, `UPDATE resource_allocations SET reserved = @p2 WHERE kernel_id = @p1 AND resource_slot_type_id = @p3`,
			pgx.NamedArgs{"p1": kernel, "p2": gibibytes(80), "p3": p.cuda})
	})
	p.waiting(3, nil)
	cpu, _ := p.e.AddSession(p.e.GroupA, "cpu")
	if got := page(t, newStore(t, p.e), 2); !slices.Equal(got, []entity.SessionID{sid(cpu)}) {
		t.Errorf("candidates = %v, want the cpu session", got)
	}
}

// A scan stops after 16 pages and the next one goes on from there.
func TestALongQueueOfWaitingSessionsIsScannedOverSeveralCalls(t *testing.T) {
	p := newParity(t)
	p.dropParity()
	p.gpuAgent(agentID(1))
	p.waiting(20, nil)
	cpu, _ := p.e.AddSession(p.e.GroupA, "cpu")
	store := newStore(t, p.e)
	if got := page(t, store, 1); len(got) != 0 {
		t.Fatalf("candidates = %v, want none in the first scan", got)
	}
	if got := page(t, store, 1); !slices.Equal(got, []entity.SessionID{sid(cpu)}) {
		t.Errorf("candidates = %v, want the cpu session", got)
	}
}

// multiNode makes the session of the fixture a multi-node one.
func (p *parity) multiNode() {
	p.e.T.Helper()
	p.e.Tx(func(tx pgx.Tx) {
		p.e.Exec(tx, `UPDATE sessions SET cluster_mode = 'multi-node' WHERE id = @p1`, pgx.NamedArgs{"p1": p.session})
	})
}

// The candidates take off what the earlier kernels of a session take of every slot, not of the
// GPU alone.
func TestTheCandidatesCountTheSlotsOfTheEarlierKernels(t *testing.T) {
	p := newParity(t)
	p.multiNode()
	p.gpuAgent(agentID(1), gpuDevice{gib: 80}, gpuDevice{gib: 80}, gpuDevice{gib: 80})
	p.gpuAgent(agentID(2), gpuDevice{gib: 80})
	p.e.Tx(func(tx pgx.Tx) {
		p.e.Exec(tx, `UPDATE agent_resources SET capacity = 10 WHERE resource_slot_type_id = @p1`, pgx.NamedArgs{"p1": p.cpu})
	})
	main := p.kernels[0]
	w1 := p.secondKernel()
	w2 := p.otherGroupKernel("x86_64")
	p.askDevices(main, 1)
	p.askDevices(w2, 2)
	for kernel, cpu := range map[uuid.UUID]string{main: "6", w1: "6", w2: "4"} {
		p.ask(kernel, p.cpu, cpu)
		p.ask(kernel, p.cuda, "0")
	}
	store := newStore(t, p.e)
	if got := page(t, store, 10); !slices.Equal(got, []entity.SessionID{sid(p.session)}) {
		t.Fatalf("candidates = %v, want the session", got)
	}
	if out := schedule(t, store, p.session); !moved(out, p.session) {
		t.Fatalf("outcome = %+v, want the session placed", out)
	}
}

// A kernel that asks for no GPU does not look at the free cuda.mem of its agent.
func TestTheCandidatesDoNotAskFreeMemoryOfAKernelWithNoGPU(t *testing.T) {
	p := newParity(t)
	p.multiNode()
	p.gpuAgent(agentID(1), gpuDevice{gib: 80})
	p.e.Tx(func(tx pgx.Tx) {
		p.e.Exec(tx, `UPDATE agent_resources SET capacity = 2 WHERE resource_slot_type_id = @p1`, pgx.NamedArgs{"p1": p.cpu})
	})
	// The second agent holds more cuda.mem than its capacity.
	p.agent(parityAgent{id: agentID(2), arch: "x86_64", rooms: map[uuid.UUID]room{
		p.cpu: full("10"), p.cuda: {capacity: "0", prereserved: "0", reserved: "1", used: "0"},
	}})
	main := p.kernels[0]
	worker := p.otherGroupKernel("x86_64")
	p.askDevices(main, 1)
	p.ask(main, p.cuda, "0")
	p.ask(main, p.cpu, "2")
	p.ask(worker, p.cpu, "4")
	store := newStore(t, p.e)
	if got := page(t, store, 10); !slices.Equal(got, []entity.SessionID{sid(p.session)}) {
		t.Fatalf("candidates = %v, want the session", got)
	}
	if out := schedule(t, store, p.session); !moved(out, p.session) {
		t.Fatalf("outcome = %+v, want the session placed", out)
	}
}

// A restarted kernel of whole devices keeps the cuda.mem the old device settled, which the
// candidates do not take off for the kernels after it.
func TestTheCandidatesKeepARestartedSessionOfWholeDevices(t *testing.T) {
	p := newParity(t)
	p.multiNode()
	p.gpuAgent(agentID(1), gpuDevice{gib: 24}, gpuDevice{gib: 24}, gpuDevice{gib: 24})
	main := p.kernels[0]
	second := p.secondKernel()
	p.askDevices(main, 1)
	for _, kernel := range []uuid.UUID{main, second} {
		p.ask(kernel, p.cuda, gibibytes(80))
	}
	store := newStore(t, p.e)
	if got := page(t, store, 10); !slices.Equal(got, []entity.SessionID{sid(p.session)}) {
		t.Fatalf("candidates = %v, want the session", got)
	}
	if out := schedule(t, store, p.session); !moved(out, p.session) {
		t.Fatalf("outcome = %+v, want the session placed", out)
	}
}
