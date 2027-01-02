package app_test

import (
	"context"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/runtime/fake"
	sessionmachine "github.com/lablup/backend.ai/internal/worker/machines/session"
)

const (
	// placementWorkers is more than one, so a loop that splits a scan would place in parallel.
	placementWorkers = 4
	// held is how long the placement of the session that must win is held back. A placement of
	// the other sessions in another part would run first.
	held = 300 * time.Millisecond
)

// holdingBack is a store that holds back the placement of the batch that has the session it is
// told to. With one batch for the scan this only delays it.
type holdingBack struct {
	sessionmachine.Store
	first func() uuid.UUID
}

func (h holdingBack) Apply(ctx context.Context, t session.Transition, ids []entity.SessionID, waitTimeout time.Duration) (session.Outcome, error) {
	if t.Phase == session.PhaseSchedule && slices.Contains(ids, entity.NewID[entity.SessionKind](h.first())) {
		select {
		case <-ctx.Done():
			return session.Outcome{}, ctx.Err()
		case <-time.After(held):
		}
	}
	return h.Store.Apply(ctx, t, ids, waitTimeout)
}

// gpus is an agent with one device of each of its models.
type gpus struct {
	*env
	cudaMemory uuid.UUID
}

const gpuMemory = int64(16) << 30

// newGPUs adds an agent with one whole device of each model and returns the ids of the models.
func newGPUs(e *env, models int) (gpus, []uuid.UUID) {
	e.t.Helper()
	g := gpus{env: e}
	if err := e.pool.QueryRow(e.t.Context(), `SELECT id FROM resource_slot_types WHERE slot_name = 'cuda.mem'`).Scan(&g.cudaMemory); err != nil {
		e.t.Fatal(err)
	}
	e.AddAgent(agentAID(), e.GroupA, 64)
	e.GiveCapacity(agentAID(), g.cudaMemory, int(gpuMemory)*models)
	out := make([]uuid.UUID, models)
	e.Tx(func(tx pgx.Tx) {
		for i := range out {
			out[i] = uuid.Must(uuid.NewV7())
			args := pgx.NamedArgs{"p1": out[i], "p2": "gpu-" + out[i].String(), "p3": gpuMemory, "p4": agentAID()}
			e.Exec(tx, `INSERT INTO device_models (id, display_name, memory) VALUES (@p1, @p2, @p3)`, args)
			e.Exec(tx, `INSERT INTO agent_devices (agent_id, device_model_id, driver, pool, device_name, memory, shareable)
				VALUES (@p4, @p1, 'gpu.nvidia.com', 'p', @p2, @p3, false)`, args)
		}
	})
	return g, out
}

// session adds a pending session of the tier that asks for one whole device of the model. It is
// added to the group with no agent and moved with its request in one transaction, so no scan
// places it before the request is there.
func (g gpus) session(model uuid.UUID, tier int) uuid.UUID {
	g.t.Helper()
	id, kernel := g.AddSession(g.GroupB, "gpu-"+uuid.Must(uuid.NewV7()).String())
	g.Tx(func(tx pgx.Tx) {
		args := pgx.NamedArgs{"p1": id, "p2": model, "p3": tier, "p4": g.GroupA, "p5": kernel, "p6": g.cudaMemory}
		g.Exec(tx, `INSERT INTO resource_allocations (kernel_id, requested, resource_slot_type_id) VALUES (@p5, 0, @p6)`, args)
		g.Exec(tx, `UPDATE kernel_groups SET cuda_devices = 1, device_model_id = @p2 WHERE session_id = @p1`, args)
		g.Exec(tx, `UPDATE sessions SET tier = @p3, resource_group_id = @p4 WHERE id = @p1`, args)
	})
	return id
}

// nextPlaced waits until one of the waiting sessions runs and returns it.
func (g gpus) nextPlaced(waiting []uuid.UUID) uuid.UUID {
	g.t.Helper()
	var placed uuid.UUID
	g.waitUntil("one of the waiting sessions to run", func() bool {
		for _, id := range waiting {
			if g.state(id) == "running" {
				placed = id
				return true
			}
		}
		return false
	})
	return placed
}

// startPlacing runs a worker with several work routines that holds back the placement of the
// batch with first().
func (g gpus) startPlacing(first func() uuid.UUID) {
	g.t.Helper()
	g.startOn(fake.NewTargetedKernels(), setup{
		workers: placementWorkers,
		wrap: func(s sessionmachine.Store) sessionmachine.Store {
			return holdingBack{Store: s, first: first}
		},
	})
}

// Four sessions of one tier wait for the one GPU: every time it is freed the oldest runs.
func TestAFreedGPUGoesToTheOldestWaitingSession(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	g, models := newGPUs(e, 1)
	holder := g.session(models[0], 0)
	// The nil id holds nothing back.
	var oldest atomic.Pointer[uuid.UUID]
	oldest.Store(&uuid.Nil)
	g.startPlacing(func() uuid.UUID { return *oldest.Load() })
	e.waitState(holder, "running")

	waiting := make([]uuid.UUID, 4)
	for i := range waiting {
		waiting[i] = g.session(models[0], 0)
	}
	for len(waiting) > 0 {
		first := waiting[0]
		oldest.Store(&first)
		e.setDesired(holder, "terminated", false)
		e.waitState(holder, "terminated")
		placed := g.nextPlaced(waiting)
		if placed != waiting[0] {
			t.Fatalf("placed session %d of %d waiting, want the oldest", slices.Index(waiting, placed), len(waiting))
		}
		holder, waiting = placed, waiting[1:]
	}
}

// Sessions of different tiers wait for the one GPU: the highest tier runs, though it is newest.
func TestAFreedGPUGoesToTheHighestTier(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	g, models := newGPUs(e, 1)
	holder := g.session(models[0], 0)
	var highest atomic.Pointer[uuid.UUID]
	highest.Store(&uuid.Nil)
	g.startPlacing(func() uuid.UUID { return *highest.Load() })
	e.waitState(holder, "running")

	waiting := []uuid.UUID{g.session(models[0], 0), g.session(models[0], 1), g.session(models[0], 2)}
	highest.Store(&waiting[2])
	e.setDesired(holder, "terminated", false)
	e.waitState(holder, "terminated")
	if placed := g.nextPlaced(waiting); placed != waiting[2] {
		t.Fatalf("placed the session of tier %d, want tier 2", slices.Index(waiting, placed))
	}
}

// The device model of the first session has no free GPU: a later session that asks for another
// model runs and the first one waits.
func TestAFreeGPUOfAnotherModelGoesToALaterSession(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	g, models := newGPUs(e, 2)
	holder := g.session(models[0], 0)
	g.startOn(fake.NewTargetedKernels(), setup{workers: placementWorkers})
	e.waitState(holder, "running")

	first := g.session(models[0], 0)
	later := g.session(models[1], 0)
	e.waitState(later, "running")
	if got := e.state(first); got != "pending" {
		t.Fatalf("session without a free GPU of its model = %s, want pending", got)
	}
}
