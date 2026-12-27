package workersession_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/session/internal/sqlgen"
)

func gibibytes(n int) string { return fmt.Sprint(int64(n) << 30) }

// agentDevice is a device of an agent; a nil model is one with no model name.
type agentDevice struct {
	model     *uuid.UUID
	memory    string
	shareable bool
}

// device adds the device to the agent.
func (p *parity) device(tx pgx.Tx, agent uuid.UUID, d agentDevice) {
	p.e.T.Helper()
	p.e.Exec(tx, `INSERT INTO agent_devices (agent_id, device_model_id, driver, pool, device_name, memory, shareable)
		VALUES (@p1, @p2, 'gpu.nvidia.com', 'p', uuid_generate_v7()::text, @p3, @p4)`,
		pgx.NamedArgs{"p1": agent, "p2": d.model, "p3": d.memory, "p4": d.shareable})
}

// model adds a device model of the memory.
func (p *parity) model(name, memory string) uuid.UUID {
	p.e.T.Helper()
	id := uuid.Must(uuid.NewV7())
	p.e.Tx(func(tx pgx.Tx) {
		p.e.Exec(tx, `INSERT INTO device_models (id, display_name, memory) VALUES (@p1, @p2, @p3)`, pgx.NamedArgs{"p1": id, "p2": name, "p3": memory})
	})
	return id
}

// gpuDevice is a device of an agent of gpuAgent.
type gpuDevice struct {
	model  *uuid.UUID
	gib    int
	shared bool
}

// gpuAgent adds an agent with the devices; its cuda.mem capacity is the sum of their memory.
func (p *parity) gpuAgent(id uuid.UUID, devices ...gpuDevice) {
	p.e.T.Helper()
	total := 0
	for _, d := range devices {
		total += d.gib
	}
	p.agent(parityAgent{id: id, arch: "x86_64", rooms: map[uuid.UUID]room{p.cpu: full("64"), p.cuda: full(gibibytes(total))}})
	p.e.Tx(func(tx pgx.Tx) {
		for _, d := range devices {
			p.device(tx, id, agentDevice{model: d.model, memory: gibibytes(d.gib), shareable: d.shared})
		}
	})
}

// wholeSession adds a session that asks for n whole devices of the model, nil for any.
func (p *parity) wholeSession(name string, n int32, model *uuid.UUID) (session, kernel uuid.UUID) {
	p.e.T.Helper()
	session, kernel = p.e.AddSession(p.e.GroupA, name)
	p.ask(kernel, p.cuda, "0")
	p.askDevices(kernel, n)
	p.e.Tx(func(tx pgx.Tx) {
		p.e.Exec(tx, `UPDATE kernel_groups SET device_model_id = @p2 WHERE session_id = @p1`, pgx.NamedArgs{"p1": session, "p2": model})
	})
	return session, kernel
}

// gpuRecord is what the placement recorded on a kernel and reserved of cuda.mem.
type gpuRecord struct {
	agent, model     uuid.UUID
	memory, reserved string
}

func (p *parity) recorded(kernel uuid.UUID) gpuRecord {
	p.e.T.Helper()
	var out gpuRecord
	err := p.e.Pool.QueryRow(p.e.T.Context(), `SELECT COALESCE(k.agent_id, '00000000-0000-0000-0000-000000000000'),
			COALESCE(k.device_model_id, '00000000-0000-0000-0000-000000000000'), COALESCE(k.device_memory::bigint::text, ''),
			COALESCE((SELECT a.reserved::bigint::text FROM resource_allocations a WHERE a.kernel_id = k.id AND a.resource_slot_type_id = $2), '')
		FROM kernels k WHERE k.id = $1`, kernel, p.cuda).Scan(&out.agent, &out.model, &out.memory, &out.reserved)
	if err != nil {
		p.e.T.Fatal(err)
	}
	return out
}

// untouched is a kernel the placement wrote nothing for.
func untouched() gpuRecord { return gpuRecord{reserved: "0"} }

func (p *parity) place(sessions ...uuid.UUID) []entity.SessionID {
	p.e.T.Helper()
	return schedule(p.e.T, newStore(p.e.T, p.e), sessions...).Moved
}

func TestTheChosenDeviceModelDecidesTheAgent(t *testing.T) {
	p := newParity(t)
	a, b := agentID(1), agentID(2)
	h100, a100 := p.model("H100", gibibytes(80)), p.model("A100", gibibytes(40))
	p.gpuAgent(a, gpuDevice{model: &a100, gib: 40})
	p.gpuAgent(b, gpuDevice{model: &h100, gib: 80})
	s, k := p.wholeSession("h100", 1, &h100)
	if got := p.place(s); len(got) != 1 {
		t.Fatalf("moved = %v, want the session", got)
	}
	if got, want := p.recorded(k), (gpuRecord{b, h100, gibibytes(80), gibibytes(80)}); got != want {
		t.Errorf("placed = %+v, want %+v", got, want)
	}
	// Every H100 is in use: the session waits though the A100 is free.
	s2, k2 := p.wholeSession("h100 again", 1, &h100)
	if got := p.place(s2); len(got) != 0 || p.recorded(k2) != untouched() {
		t.Fatalf("moved = %v, kernel %+v, want the session to wait", got, p.recorded(k2))
	}
	s3, k3 := p.wholeSession("any", 1, nil)
	if got := p.place(s3); len(got) != 1 {
		t.Fatalf("moved = %v, want the session", got)
	}
	if got, want := p.recorded(k3), (gpuRecord{a, a100, gibibytes(40), gibibytes(40)}); got != want {
		t.Errorf("placed = %+v, want %+v", got, want)
	}
}

func TestAnAgentOfDevicesOfSeveralMemoriesUsesEveryDevice(t *testing.T) {
	p := newParity(t)
	p.gpuAgent(agentID(1), gpuDevice{gib: 40}, gpuDevice{gib: 80})
	s1, k1 := p.wholeSession("one", 1, nil)
	s2, k2 := p.wholeSession("two", 1, nil)
	s3, _ := p.wholeSession("three", 1, nil)
	if got := p.place(s1, s2, s3); len(got) != 2 {
		t.Fatalf("moved = %v, want two sessions", got)
	}
	// The smaller device goes first, and each kernel holds the memory it records.
	if got, want := p.recorded(k1), (gpuRecord{agentID(1), uuid.Nil, gibibytes(40), gibibytes(40)}); got != want {
		t.Errorf("first = %+v, want %+v", got, want)
	}
	if got, want := p.recorded(k2), (gpuRecord{agentID(1), uuid.Nil, gibibytes(80), gibibytes(80)}); got != want {
		t.Errorf("second = %+v, want %+v", got, want)
	}
}

// A session of two kernels of one device each takes two devices, and leaves nothing when only one
// of them fits.
func TestTheKernelsOfASessionDoNotShareADevice(t *testing.T) {
	for _, mode := range []string{"single-node", "multi-node"} {
		t.Run(mode, func(t *testing.T) {
			p := newParity(t)
			p.dropParity()
			p.gpuAgent(agentID(1), gpuDevice{gib: 80})
			s, k1 := p.wholeSession("two", 1, nil)
			p.e.SetClusterMode(s, mode)
			k2 := p.e.AddKernel(s, 2)
			p.ask(k2, p.cuda, "0")
			if got := p.place(s); len(got) != 0 {
				t.Fatalf("moved = %v, want the session to wait", got)
			}
			if got := candidates(t, newStore(t, p.e)); len(got) != 0 {
				t.Errorf("candidates = %v, want none", got)
			}
			for _, k := range []uuid.UUID{k1, k2} {
				if got := p.recorded(k); got != untouched() {
					t.Errorf("kernel = %+v, want nothing recorded or reserved", got)
				}
			}
			// One node needs both devices; two nodes take one kernel each.
			first, devices := agentID(1), []gpuDevice{{gib: 80}}
			if mode == "single-node" {
				first, devices = agentID(2), []gpuDevice{{gib: 80}, {gib: 80}}
			}
			p.gpuAgent(agentID(2), devices...)
			if got := candidates(t, newStore(t, p.e)); len(got) != 1 {
				t.Errorf("candidates = %v, want the session", got)
			}
			if got := p.place(s); len(got) != 1 {
				t.Fatalf("moved = %v, want the session", got)
			}
			if a, b := p.recorded(k1), p.recorded(k2); a.agent != first || b.agent != agentID(2) || a.memory != gibibytes(80) || b.memory != gibibytes(80) {
				t.Errorf("kernels = %+v and %+v, want them on %s and %s", a, b, first, agentID(2))
			}
		})
	}
}

func TestConcurrentPlacementsDoNotGoPastTheDevices(t *testing.T) {
	p := newParity(t)
	p.gpuAgent(agentID(1), gpuDevice{gib: 80})
	store, transition := newStore(t, p.e), scheduleTransition(t)
	var sessions []entity.SessionID
	for i := range 4 {
		s, _ := p.wholeSession(fmt.Sprint(i), 1, nil)
		sessions = append(sessions, sid(s))
	}
	moved := make(chan int, len(sessions))
	ctx := workerCtx(t)
	var wg sync.WaitGroup
	for _, s := range sessions {
		wg.Go(func() {
			out, err := store.Apply(ctx, transition, []entity.SessionID{s}, 0)
			if err != nil {
				t.Error(err)
			}
			moved <- len(out.Moved)
		})
	}
	wg.Wait()
	close(moved)
	total := 0
	for n := range moved {
		total += n
	}
	if total != 1 {
		t.Errorf("%d sessions placed on one device, want 1", total)
	}
}

func TestAnAgentWithAKernelOfNoDeviceRecordTakesNoGPU(t *testing.T) {
	p := newParity(t)
	p.gpuAgent(agentID(1), gpuDevice{gib: 80}, gpuDevice{gib: 80})
	p.gpuAgent(agentID(2), gpuDevice{gib: 80})
	old, kernel := p.wholeSession("old", 1, nil)
	holding(p.e.T, p.e, old)
	p.e.Tx(func(tx pgx.Tx) {
		p.e.Exec(tx, `UPDATE kernels SET agent_id = @p1, state = 'running' WHERE id = @p2`, pgx.NamedArgs{"p1": agentID(1), "p2": kernel})
		p.e.Exec(tx, `UPDATE resource_allocations SET requested = @p2, reserved = @p2 WHERE kernel_id = @p1 AND resource_slot_type_id = @p3`,
			pgx.NamedArgs{"p1": kernel, "p2": gibibytes(80), "p3": p.cuda})
	})
	s, k := p.wholeSession("new", 1, nil)
	if got := p.place(s); len(got) != 1 || p.recorded(k).agent != agentID(2) {
		t.Fatalf("moved = %v, kernel %+v, want the second agent", got, p.recorded(k))
	}
}

// The kernel of a restart copies the cuda.mem its old kernel settled; the placement settles it
// again by the device it chooses.
func TestAKernelPlacedAgainSettlesByItsNewDevice(t *testing.T) {
	p := newParity(t)
	p.dropParity()
	p.gpuAgent(agentID(1), gpuDevice{gib: 80})
	s, old := p.wholeSession("restart", 1, nil)
	if got := p.place(s); len(got) != 1 {
		t.Fatalf("moved = %v, want the session", got)
	}
	p.gpuAgent(agentID(2), gpuDevice{gib: 40})
	var kernel uuid.UUID
	p.e.Tx(func(tx pgx.Tx) {
		q, ctx := sqlgen.New(), p.e.T.Context()
		rows, err := q.RetireKernels(ctx, tx, []uuid.UUID{s})
		if err != nil || len(rows) != 1 {
			t.Fatalf("retire = %v, %v", rows, err)
		}
		made, err := q.InsertKernelsLike(ctx, tx, []uuid.UUID{old})
		if err != nil || len(made) != 1 {
			t.Fatalf("insert = %v, %v", made, err)
		}
		kernel = made[0].ID
		if err := q.CopyAllocations(ctx, tx, sqlgen.CopyAllocationsParams{NewIds: []uuid.UUID{kernel}, OldIds: []uuid.UUID{old}}); err != nil {
			t.Fatal(err)
		}
		if err := q.FreeAllocations(ctx, tx, []uuid.UUID{old}); err != nil {
			t.Fatal(err)
		}
		p.e.Exec(tx, `UPDATE sessions SET state = 'pending' WHERE id = @p1`, pgx.NamedArgs{"p1": s})
		p.e.Exec(tx, `UPDATE agents SET schedulable = false WHERE id = @p1`, pgx.NamedArgs{"p1": agentID(1)})
	})
	// The copied request holds 80 GiB; the candidates still find the 40 GiB device.
	store := newStore(t, p.e)
	if got := candidates(t, store); len(got) != 1 || got[0] != sid(s) {
		t.Fatalf("candidates = %v, want the session", got)
	}
	if got := schedule(t, store, s); !moved(got, s) {
		t.Fatalf("outcome = %+v, want the session placed", got)
	}
	if got, want := p.recorded(kernel), (gpuRecord{agentID(2), uuid.Nil, gibibytes(40), gibibytes(40)}); got != want {
		t.Errorf("placed = %+v, want %+v", got, want)
	}
}

func TestTheAgentOfAGPURequest(t *testing.T) {
	a, b := agentID(1), agentID(2)
	whole := func(n int32) func(*parity) (uuid.UUID, uuid.UUID) {
		return func(p *parity) (uuid.UUID, uuid.UUID) { return p.wholeSession("s", n, nil) }
	}
	share := func(gib int) func(*parity) (uuid.UUID, uuid.UUID) {
		return func(p *parity) (uuid.UUID, uuid.UUID) {
			s, k := p.e.AddSession(p.e.GroupA, "s")
			p.ask(k, p.cuda, gibibytes(gib))
			return s, k
		}
	}
	for name, tc := range map[string]struct {
		a, b []gpuDevice
		ask  func(*parity) (uuid.UUID, uuid.UUID)
		// held is the GiB of cuda.mem reserved on a.
		held int
		// want is the agent, the nil id for a session that waits.
		want uuid.UUID
	}{
		"a share over the memory of one device": {
			a: []gpuDevice{{gib: 40, shared: true}, {gib: 40, shared: true}}, b: []gpuDevice{{gib: 80, shared: true}}, ask: share(50), want: b,
		},
		"a share needs a shareable device":  {a: []gpuDevice{{gib: 40}}, b: []gpuDevice{{gib: 40, shared: true}}, ask: share(10), want: b},
		"an agent with no device":           {ask: share(1)},
		"whole devices need that many free": {a: []gpuDevice{{gib: 40}}, b: []gpuDevice{{gib: 40}, {gib: 40}}, ask: whole(2), want: b},
		"the free cuda.mem covers the devices": {
			a: []gpuDevice{{gib: 40}, {gib: 40}}, ask: whole(2), held: 10,
		},
	} {
		t.Run(name, func(t *testing.T) {
			p := newParity(t)
			p.gpuAgent(a, tc.a...)
			p.gpuAgent(b, tc.b...)
			p.e.Tx(func(tx pgx.Tx) {
				p.e.Exec(tx, `UPDATE agent_resources SET reserved = @p2 WHERE agent_id = @p1 AND resource_slot_type_id = @p3`,
					pgx.NamedArgs{"p1": a, "p2": gibibytes(tc.held), "p3": p.cuda})
			})
			s, k := tc.ask(p)
			moved := p.place(s)
			if got := p.recorded(k).agent; got != tc.want || (len(moved) == 1) != (tc.want != uuid.Nil) {
				t.Errorf("agent = %s, moved %v, want %s", got, moved, tc.want)
			}
		})
	}
}

// A node report that removes a device while a placement waits for the lock of the agent: the
// placement reads the devices again and records nothing of the removed one.
func TestADeviceRemovedDuringThePlacementIsNotRecorded(t *testing.T) {
	for name, second := range map[string]bool{"the session waits": false, "the next agent takes it": true} {
		t.Run(name, func(t *testing.T) {
			p := newParity(t)
			h100 := p.model("H100", gibibytes(80))
			p.gpuAgent(agentID(1), gpuDevice{model: &h100, gib: 80})
			if second {
				p.gpuAgent(agentID(2), gpuDevice{model: &h100, gib: 80})
			}
			s, k := p.wholeSession("h100", 1, &h100)
			store, transition, ctx := newStore(t, p.e), scheduleTransition(t), workerCtx(t)
			report, err := p.e.Pool.Begin(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = report.Rollback(context.WithoutCancel(t.Context())) }()
			// As a report does: the row of the agent first, then its devices.
			p.e.Exec(report, `UPDATE agents SET version = '2' WHERE id = @p1`, pgx.NamedArgs{"p1": agentID(1)})
			p.e.Exec(report, `UPDATE agent_devices SET gone_at = now() WHERE agent_id = @p1`, pgx.NamedArgs{"p1": agentID(1)})
			done := make(chan error, 1)
			go func() {
				_, err := store.Apply(ctx, transition, []entity.SessionID{sid(s)}, 0)
				done <- err
			}()
			p.awaitLockWait()
			if err := report.Commit(t.Context()); err != nil {
				t.Fatal(err)
			}
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			want := untouched()
			if second {
				want = gpuRecord{agentID(2), h100, gibibytes(80), gibibytes(80)}
			}
			if got := p.recorded(k); got != want {
				t.Errorf("recorded = %+v, want %+v", got, want)
			}
		})
	}
}

// awaitLockWait returns when a transaction of the database waits for a lock.
func (p *parity) awaitLockWait() {
	p.e.T.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		var n int
		err := p.e.Pool.QueryRow(p.e.T.Context(), `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&n)
		if err != nil {
			p.e.T.Fatal(err)
		}
		if n > 0 {
			return
		}
	}
	p.e.T.Fatal("nothing waits for a lock")
}
