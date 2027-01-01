package replicaallocation_test

import (
	"context"
	"errors"
	"math/big"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/ruletest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/store/common/devicecount"
	"github.com/lablup/backend.ai/internal/store/common/replicaallocation"
)

const memory = "85899345920"

type fixture struct {
	t                              *testing.T
	pool                           *pgxpool.Pool
	agent, replica, device, others uuid.UUID
}

// add inserts a replica on the agent, nil for one that is not placed.
func (f fixture) add(agent *uuid.UUID) uuid.UUID {
	f.t.Helper()
	id := uuid.Must(uuid.NewV7())
	err := pgx.BeginFunc(f.t.Context(), f.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(f.t.Context(), `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		_, err := tx.Exec(f.t.Context(), `INSERT INTO replicas (id, deployment_id, replica_group_id, revision_id, state, state_changed_at, agent_id)
			VALUES ($1, $1, $1, $1, 'running', now(), $2)`, id, agent)
		return err
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return id
}

// newFixture has an agent with one device and a replica on it. others is a device of another
// agent.
func newFixture(t *testing.T) fixture {
	t.Helper()
	f := fixture{t: t, pool: dbtest.New(t), agent: uuid.Must(uuid.NewV7()), replica: uuid.Must(uuid.NewV7()),
		device: uuid.Must(uuid.NewV7()), others: uuid.Must(uuid.NewV7())}
	seed.NewCudaMemSlot(t, f.pool)
	err := pgx.BeginFunc(t.Context(), f.pool, func(tx pgx.Tx) error {
		exec := func(sql string, args pgx.NamedArgs) {
			if _, err := tx.Exec(t.Context(), sql, args); err != nil {
				t.Fatalf("%s: %v", sql, err)
			}
		}
		// The fixture names only the rows the writes and reads join.
		exec(`SET LOCAL session_replication_role = replica`, nil)
		exec(`INSERT INTO agents (id, name, resource_group_id, version, architecture) VALUES (@id, 'a', @id, '1', 'x86_64')`,
			pgx.NamedArgs{"id": f.agent})
		exec(`INSERT INTO agent_resources (agent_id, resource_slot_type_id, capacity)
			SELECT @id, id, 64 FROM resource_slot_types WHERE slot_name = 'cpu'`, pgx.NamedArgs{"id": f.agent})
		for device, agent := range map[uuid.UUID]uuid.UUID{f.device: f.agent, f.others: uuid.Must(uuid.NewV7())} {
			exec(`INSERT INTO agent_devices (id, agent_id, driver, pool, device_name, memory) VALUES (@id, @agent, 'd', 'p', 'g', @memory)`,
				pgx.NamedArgs{"id": device, "agent": agent, "memory": memory})
		}
		exec(`INSERT INTO replicas (id, deployment_id, replica_group_id, revision_id, state, state_changed_at, agent_id)
			VALUES (@id, @id, @id, @id, 'running', now(), @agent)`, pgx.NamedArgs{"id": f.replica, "agent": f.agent})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func (f fixture) placement() replicaallocation.Placement {
	return replicaallocation.Placement{
		Replica: f.replica,
		Slots:   []replicaallocation.Slot{{Name: "cpu", Quantity: "4"}, {Name: "cuda.mem", Quantity: memory}},
		Devices: []replicaallocation.Device{{AgentDeviceID: f.device, Memory: memory}},
	}
}

func (f fixture) record(p replicaallocation.Placement) error {
	return dbtest.InTx(f.t, f.pool, func(tx pgx.Tx) error {
		return replicaallocation.New().Record(f.t.Context(), tx, p)
	})
}

func (f fixture) free() {
	f.t.Helper()
	err := dbtest.InTx(f.t, f.pool, func(tx pgx.Tx) error {
		return replicaallocation.New().Free(f.t.Context(), tx, []uuid.UUID{f.replica})
	})
	if err != nil {
		f.t.Fatal(err)
	}
}

// used is the used quantity of cpu and of cuda.mem of the agent, "" for a slot with no row.
func (f fixture) used() (cpu, cuda string) {
	f.t.Helper()
	err := f.pool.QueryRow(f.t.Context(), `SELECT
		COALESCE(max(r.used::bigint::text) FILTER (WHERE t.slot_name = 'cpu'), ''),
		COALESCE(max(r.used::bigint::text) FILTER (WHERE t.slot_name = 'cuda.mem'), '')
		FROM agent_resources r JOIN resource_slot_types t ON t.id = r.resource_slot_type_id WHERE r.agent_id = $1`, f.agent).Scan(&cpu, &cuda)
	if err != nil {
		f.t.Fatal(err)
	}
	return cpu, cuda
}

func (f fixture) holds() []devicecount.Hold {
	f.t.Helper()
	agents, err := dbtest.InTxValue(f.t, f.pool, func(tx pgx.Tx) ([]devicecount.Agent, error) {
		return devicecount.New().Agents(f.t.Context(), tx, []entity.AgentID{entity.NewID[entity.AgentKind](f.agent)})
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return agents[0].Holds
}

func TestAReplicaIsCountedOnceUntilItIsFreed(t *testing.T) {
	f := newFixture(t)
	for range 2 {
		if err := f.record(f.placement()); err != nil {
			t.Fatal(err)
		}
	}
	// The agent has no row of cuda.mem: the record makes one.
	if cpu, cuda := f.used(); cpu != "4" || cuda != memory {
		t.Fatalf("used = %s cpu, %s cuda.mem, want 4 and %s once", cpu, cuda, memory)
	}
	holds := f.holds()
	if len(holds) != 1 || holds[0].Devices != 1 || len(holds[0].Received) != 1 || holds[0].Received[0].DeviceID != f.device {
		t.Fatalf("holds = %+v, want one whole device", holds)
	}
	for range 2 {
		f.free()
		if cpu, cuda := f.used(); cpu != "0" || cuda != "0" {
			t.Fatalf("used = %s cpu, %s cuda.mem, want 0", cpu, cuda)
		}
	}
	if got := f.holds(); len(got) != 0 {
		t.Fatalf("holds of a freed replica = %+v", got)
	}
	// A record after the free does not take the quantities again.
	if err := f.record(f.placement()); err != nil {
		t.Fatal(err)
	}
	if cpu, cuda := f.used(); cpu != "0" || cuda != "0" {
		t.Fatalf("used after a record of a freed replica = %s cpu, %s cuda.mem", cpu, cuda)
	}
}

// A replica that got part of a device takes that much of its shared memory and no whole device.
func TestAReplicaWithPartOfADeviceLeavesTheRestShared(t *testing.T) {
	f := newFixture(t)
	if _, err := f.pool.Exec(t.Context(), `UPDATE agent_devices SET shareable = true WHERE id = $1`, f.device); err != nil {
		t.Fatal(err)
	}
	const got = "10737418240"
	p := f.placement()
	p.Slots = []replicaallocation.Slot{{Name: "cuda.mem", Quantity: got}}
	p.Devices = []replicaallocation.Device{{AgentDeviceID: f.device, Memory: got}}
	if err := f.record(p); err != nil {
		t.Fatal(err)
	}
	holds := f.holds()
	if len(holds) != 1 || holds[0].Devices != 0 {
		t.Fatalf("holds = %+v, want a share", holds)
	}
	agents, err := dbtest.InTxValue(t, f.pool, func(tx pgx.Tx) ([]devicecount.Agent, error) {
		return devicecount.New().Agents(t.Context(), tx, []entity.AgentID{entity.NewID[entity.AgentKind](f.agent)})
	})
	if err != nil {
		t.Fatal(err)
	}
	node := ruletest.GPUNode(agents[0])
	if node.Unrecorded || len(node.Groups) != 1 || node.Groups[0].Whole != 0 || node.Groups[0].ShareableFree.Cmp(big.NewRat(70<<30, 1)) != 0 {
		t.Fatalf("node = %+v, want no whole device and 70 GiB of shared memory", node)
	}
}

// A replica that holds cuda.mem and has no device record leaves which devices are free unknown.
func TestAReplicaWithNoDeviceRecordLeavesNoGPUFree(t *testing.T) {
	f := newFixture(t)
	p := f.placement()
	p.Devices = nil
	if err := f.record(p); err != nil {
		t.Fatal(err)
	}
	agents, err := dbtest.InTxValue(t, f.pool, func(tx pgx.Tx) ([]devicecount.Agent, error) {
		return devicecount.New().Agents(t.Context(), tx, []entity.AgentID{entity.NewID[entity.AgentKind](f.agent)})
	})
	if err != nil {
		t.Fatal(err)
	}
	node := ruletest.GPUNode(agents[0])
	if !node.Unrecorded || len(node.Groups) != 1 || node.Groups[0].Free() != 0 {
		t.Fatalf("node = %+v, want no free device", node)
	}
}

// A free that comes while a record is open waits for it and frees what it wrote.
func TestAFreeWaitsForARecord(t *testing.T) {
	f := newFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	tx, err := f.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := replicaallocation.New().Record(ctx, tx, f.placement()); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		done <- pgx.BeginFunc(ctx, f.pool, func(other pgx.Tx) error {
			return replicaallocation.New().Free(ctx, other, []uuid.UUID{f.replica})
		})
	}()
	for waiting := false; !waiting; {
		err := f.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock')`).Scan(&waiting)
		if err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-done:
			t.Fatalf("the free did not wait for the record: %v", err)
		default:
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if cpu, cuda := f.used(); cpu != "0" || cuda != "0" {
		t.Fatalf("used = %s cpu, %s cuda.mem, want 0", cpu, cuda)
	}
	if got := f.holds(); len(got) != 0 {
		t.Fatalf("holds = %+v, want none", got)
	}
}

func TestARefusedRecordWritesNothing(t *testing.T) {
	f := newFixture(t)
	slot := f.placement()
	slot.Slots = append(slot.Slots, replicaallocation.Slot{Name: "no.such", Quantity: "1"})
	device := f.placement()
	device.Devices = []replicaallocation.Device{{AgentDeviceID: f.others, Memory: memory}}
	replica := f.placement()
	replica.Replica = uuid.Must(uuid.NewV7())
	twice := f.placement()
	twice.Slots = append(twice.Slots, twice.Slots[0])
	deviceTwice := f.placement()
	deviceTwice.Devices = append(deviceTwice.Devices, deviceTwice.Devices[0])
	unplaced := f.placement()
	unplaced.Replica = f.add(nil)
	for name, tc := range map[string]struct {
		in   replicaallocation.Placement
		want errcode.Kind
	}{
		"slot":    {slot, errcode.InvalidInput},
		"device":  {device, errcode.InvalidInput},
		"replica": {replica, errcode.NotFound},

		"slot named twice":         {twice, errcode.InvalidInput},
		"device named twice":       {deviceTwice, errcode.InvalidInput},
		"replica without an agent": {unplaced, errcode.Conflict},
	} {
		if err := f.record(tc.in); !errors.Is(err, tc.want) {
			t.Errorf("%s = %v, want %v", name, err, tc.want)
		}
	}
	if cpu, cuda := f.used(); cpu != "0" || cuda != "" {
		t.Fatalf("used = %s cpu, %q cuda.mem, want nothing written", cpu, cuda)
	}
}
