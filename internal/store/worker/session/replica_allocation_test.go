package workersession_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/common/replicaallocation"
)

// replica adds a replica without a session on the agent and records what it holds.
func (p *parity) replica(agent uuid.UUID, slots []replicaallocation.Slot, devices []replicaallocation.Device) uuid.UUID {
	p.e.T.Helper()
	id := uuid.Must(uuid.NewV7())
	p.e.Tx(func(tx pgx.Tx) {
		p.e.Exec(tx, `INSERT INTO replicas (id, deployment_id, replica_group_id, revision_id, state, state_changed_at, agent_id)
			VALUES (@p1, @p1, @p1, @p1, 'running', now(), @p2)`, pgx.NamedArgs{"p1": id, "p2": agent})
	})
	err := dbtest.InTx(p.e.T, p.e.Pool, func(tx pgx.Tx) error {
		return replicaallocation.New().Record(p.e.T.Context(), tx, replicaallocation.Placement{Replica: id, Slots: slots, Devices: devices})
	})
	if err != nil {
		p.e.T.Fatal(err)
	}
	return id
}

func (p *parity) freeReplica(id uuid.UUID) {
	p.e.T.Helper()
	err := dbtest.InTx(p.e.T, p.e.Pool, func(tx pgx.Tx) error {
		return replicaallocation.New().Free(p.e.T.Context(), tx, []uuid.UUID{id})
	})
	if err != nil {
		p.e.T.Fatal(err)
	}
}

func TestASessionDoesNotTakeWhatAReplicaHolds(t *testing.T) {
	p := newParity(t)
	p.dropParity()
	agent := agentID(1)
	p.agent(parityAgent{id: agent, arch: "x86_64", rooms: map[uuid.UUID]room{p.cpu: full("64")}})
	replica := p.replica(agent, []replicaallocation.Slot{{Name: "cpu", Quantity: "30"}}, nil)
	s, k := p.e.AddSession(p.e.GroupA, "cpu")
	p.ask(k, p.cpu, "40")
	if got := p.place(s); len(got) != 0 {
		t.Fatalf("moved = %v, want the session to wait", got)
	}
	p.freeReplica(replica)
	if got := p.place(s); len(got) != 1 {
		t.Fatalf("moved = %v, want the session after the replica is freed", got)
	}
}

func TestASessionDoesNotTakeTheDeviceOfAReplica(t *testing.T) {
	p := newParity(t)
	p.dropParity()
	agent := agentID(1)
	p.gpuAgent(agent, gpuDevice{gib: 80})
	var device uuid.UUID
	if err := p.e.Pool.QueryRow(t.Context(), `SELECT id FROM agent_devices WHERE agent_id = $1`, agent).Scan(&device); err != nil {
		t.Fatal(err)
	}
	// The cuda.mem capacity is over what the device has and the replica holds little of it, so
	// only the device record refuses the session.
	p.e.Tx(func(tx pgx.Tx) {
		p.e.Exec(tx, `UPDATE agent_resources SET capacity = @p2 WHERE agent_id = @p1 AND resource_slot_type_id = @p3`,
			pgx.NamedArgs{"p1": agent, "p2": gibibytes(200), "p3": p.cuda})
	})
	replica := p.replica(agent, []replicaallocation.Slot{{Name: "cuda.mem", Quantity: "0.000001"}},
		[]replicaallocation.Device{{AgentDeviceID: device, Memory: gibibytes(80)}})
	s, k := p.wholeSession("gpu", 1, nil)
	if got := p.place(s); len(got) != 0 || p.recorded(k) != untouched() {
		t.Fatalf("moved = %v, kernel %+v, want the session to wait", got, p.recorded(k))
	}
	p.freeReplica(replica)
	if got := p.place(s); len(got) != 1 || p.recorded(k).agent != agent {
		t.Fatalf("moved = %v, kernel %+v, want the session on the freed device", got, p.recorded(k))
	}
}

// A placement that starts while a record is open finds the agent free, waits at the lock of the
// agent and then takes nothing.
func TestAPlacementWaitsForARecord(t *testing.T) {
	p := newParity(t)
	p.dropParity()
	agent := agentID(1)
	p.agent(parityAgent{id: agent, arch: "x86_64", rooms: map[uuid.UUID]room{p.cpu: full("64")}})
	replica := uuid.Must(uuid.NewV7())
	p.e.Tx(func(tx pgx.Tx) {
		p.e.Exec(tx, `INSERT INTO replicas (id, deployment_id, replica_group_id, revision_id, state, state_changed_at, agent_id)
			VALUES (@p1, @p1, @p1, @p1, 'running', now(), @p2)`, pgx.NamedArgs{"p1": replica, "p2": agent})
	})
	s, k := p.e.AddSession(p.e.GroupA, "cpu")
	p.ask(k, p.cpu, "40")
	store, transition := newStore(t, p.e), scheduleTransition(t)
	ctx, cancel := context.WithTimeout(workerCtx(t), time.Minute)
	defer cancel()
	tx, err := p.e.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	err = replicaallocation.New().Record(ctx, tx, replicaallocation.Placement{
		Replica: replica, Slots: []replicaallocation.Slot{{Name: "cpu", Quantity: "30"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	type result struct {
		out session.Outcome
		err error
	}
	done := make(chan result, 1)
	go func() {
		out, err := store.Apply(ctx, transition, []entity.SessionID{sid(s)}, 0)
		done <- result{out, err}
	}()
	for waiting := false; !waiting; {
		err := p.e.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock')`).Scan(&waiting)
		if err != nil {
			t.Fatal(err)
		}
		select {
		case got := <-done:
			t.Fatalf("the placement did not wait for the record: %+v", got)
		default:
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	got := <-done
	if got.err != nil || len(got.out.Moved) != 0 {
		t.Fatalf("placement = %+v, want the session to wait", got)
	}
}
