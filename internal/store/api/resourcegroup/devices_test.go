package resourcegroupstore_test

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
)

const (
	bigDevice   = int64(80) << 30
	smallDevice = int64(40) << 30
)

// deviceFixture inserts devices and kernels, naming only the rows the reads join.
type deviceFixture struct {
	t     *testing.T
	tx    pgx.Tx
	model uuid.UUID
	n     int
}

func (f *deviceFixture) exec(sql string, args pgx.NamedArgs) {
	f.t.Helper()
	if _, err := f.tx.Exec(f.t.Context(), sql, args); err != nil {
		f.t.Fatalf("%s: %v", sql, err)
	}
}

// device inserts a device of the agent, of no model when model is the nil id.
func (f *deviceFixture) device(agent, model uuid.UUID, memory int64, gone bool) uuid.UUID {
	f.t.Helper()
	id := uuid.Must(uuid.NewV7())
	f.exec(`INSERT INTO agent_devices (id, agent_id, device_model_id, driver, pool, device_name, memory, shareable, gone_at)
		VALUES (@id, @agent, NULLIF(@model, '00000000-0000-0000-0000-000000000000'::uuid), 'd', 'p', @name, @memory, true, CASE WHEN @gone::bool THEN now() END)`,
		pgx.NamedArgs{"id": id, "agent": agent, "model": model, "name": id.String(), "memory": memory, "gone": gone})
	return id
}

// heldGPU is the GPU of one kernel: whole devices or a share of amount bytes, recorded in the
// model of the fixture or not, with the device it got unless it is the nil id.
type heldGPU struct {
	whole    int
	amount   int64
	recorded bool
	received uuid.UUID
}

func (f *deviceFixture) kernel(agent uuid.UUID, h heldGPU) {
	f.t.Helper()
	f.n++
	args := pgx.NamedArgs{"id": uuid.Must(uuid.NewV7()), "group": uuid.Must(uuid.NewV7()), "agent": agent, "index": f.n,
		"whole": h.whole, "amount": h.amount, "model": nil, "memory": nil, "device": h.received}
	if h.recorded {
		args["model"], args["memory"] = f.model, bigDevice
	}
	f.exec(`INSERT INTO kernel_groups (id, session_id, role, replica_count, image_name, cuda_devices) VALUES (@group, @group, 'main', 1, 'img', @whole)`, args)
	f.exec(`INSERT INTO kernels (id, session_id, kernel_group_id, cluster_idx, local_rank, cluster_hostname, state, state_changed_at, updated_at, agent_id, device_model_id, device_memory)
		VALUES (@id, @id, @group, @index, 0, 'main1', 'running', now(), now(), @agent, @model, @memory)`, args)
	f.exec(`INSERT INTO resource_allocations (kernel_id, requested, used, resource_slot_type_id)
		SELECT @id, @amount, @amount, id FROM resource_slot_types WHERE slot_name = 'cuda.mem'`, args)
	if h.received != uuid.Nil {
		f.exec(`INSERT INTO kernel_devices (kernel_id, agent_device_id, memory) VALUES (@id, @device, @amount)`, args)
	}
}

// devicesOf inserts the devices and the kernels of a group and returns the id of the model.
// The agent a has 4 devices of the model and 1 gone one, 1 unnamed device, a kernel of a whole
// device and a share of half a device. The agent b has 2 devices and a kernel with no record.
// The agents that cannot take sessions have 1 device each.
func (e *env) devicesOf(t *testing.T, rg resourcegroup.ResourceGroup) uuid.UUID {
	t.Helper()
	seed.NewCudaMemSlot(t, e.pool)
	take := agentKind{schedulable: true, alive: true}
	a := e.addAgent(t, rg, "dev-a", take)
	b := e.addAgent(t, rg, "dev-b", take)
	off := e.addAgent(t, rg, "dev-off", agentKind{alive: true})
	lost := e.addAgent(t, rg, "dev-lost", agentKind{schedulable: true})
	relabeled := e.addAgent(t, rg, "dev-relabeled", take)
	model := uuid.Must(uuid.NewV7())
	err := pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error {
		f := &deviceFixture{t: t, tx: tx, model: model}
		f.exec(`SET LOCAL session_replication_role = replica`, nil)
		f.exec(`INSERT INTO device_models (id, display_name, memory) VALUES (@id, 'H100', @memory)`, pgx.NamedArgs{"id": model, "memory": bigDevice})
		f.exec(`UPDATE agents SET node_label_value = 'unselected' WHERE id = @id`, pgx.NamedArgs{"id": relabeled})
		first := f.device(a, model, bigDevice, false)
		for range 3 {
			f.device(a, model, bigDevice, false)
		}
		f.device(a, model, bigDevice, true)
		f.device(a, uuid.Nil, smallDevice, false)
		for range 2 {
			f.device(b, model, bigDevice, false)
		}
		for _, agent := range []uuid.UUID{off, lost, relabeled} {
			f.device(agent, model, bigDevice, false)
		}
		f.kernel(a, heldGPU{whole: 1, amount: bigDevice, recorded: true})
		f.kernel(a, heldGPU{amount: bigDevice / 2, recorded: true, received: first})
		f.kernel(b, heldGPU{whole: 1, amount: bigDevice})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return model
}

// A user who may read the group gets the total and free count per device model of the agents
// that take sessions, without the READ of an agent; a group it may not read is refused.
func TestInfoCountsTheDevicesPerModel(t *testing.T) {
	e := newEnv(t)
	rg, hidden := e.create(t, "devices"), e.create(t, "devices-hidden")
	model := e.devicesOf(t, rg)
	p := e.addProject(t)
	e.linkProject(t, p, rg)
	user := e.addUserID(t)
	ctx := e.userWithRole(t, user.UUID(), roleGrant{ScopeType: entity.ProjectKind{}.Type(), ScopeID: p.UUID(), On: resourcegroup.Type(), Perm: rbac.PermissionRead})

	got, err := e.store.Info(ctx, []entity.ResourceGroupID{rg.ID, hidden.ID})
	if err != nil || len(got.Successes) != 1 || len(got.Failed) != 1 || got.Failed[0].ID != hidden.ID || !errors.Is(got.Failed[0].Err, errcode.Forbidden) {
		t.Fatalf("info = %+v, %v, want the devices of one group and the other forbidden", got, err)
	}
	devices := got.Successes[0].Devices
	if len(devices) != 2 {
		t.Fatalf("devices = %+v, want the unnamed memory and the model", devices)
	}
	if d := devices[0]; d.DeviceModelID != nil || d.Memory != "42949672960" || d.Total != 1 || d.Free != 1 {
		t.Errorf("unnamed = %+v, want 1 of 1 free", d)
	}
	// a has 4 devices, 1 held whole and 1 by the share; the 2 of b are not free.
	if d := devices[1]; d.DeviceModelID == nil || d.DeviceModelID.UUID() != model || d.Memory != "85899345920" || d.Total != 6 || d.Free != 2 {
		t.Errorf("the model = %+v, want 2 of 6 free", d)
	}
}

// statementCount counts the queries a pool sends, without the savepoint of each item of the
// bulk read.
type statementCount struct{ n atomic.Int64 }

func (c *statementCount) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	if sql := strings.ToLower(d.SQL); !strings.HasPrefix(sql, "savepoint") && !strings.HasPrefix(sql, "release savepoint") {
		c.n.Add(1)
	}
	return ctx
}

func (*statementCount) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func TestInfoReadsAllGroupsAtOnce(t *testing.T) {
	e := newEnv(t)
	one, two, three := e.create(t, "count-one"), e.create(t, "count-two"), e.create(t, "count-three")
	e.devicesOf(t, one)
	count := &statementCount{}
	config := e.pool.Config()
	dbtest.Trace(config, count)
	pool, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	singletons, err := rbacstore.LoadSingletons(t.Context(), e.pool)
	if err != nil {
		t.Fatal(err)
	}
	store := buildStore(t, pool, storeParts{singletons: singletons, audit: &recorder{}, wakeup: dropWake{}})
	statements := func(ids ...entity.ResourceGroupID) int64 {
		t.Helper()
		before := count.n.Load()
		got, err := store.Info(e.admin, ids)
		if err != nil || len(got.Successes) != len(ids) {
			t.Fatalf("info = %+v, %v", got, err)
		}
		return count.n.Load() - before
	}
	statements(one.ID) // the statements of a new connection
	if single, all := statements(one.ID), statements(one.ID, two.ID, three.ID); single != all {
		t.Errorf("queries = %d for one group and %d for three", single, all)
	}
}

// The devices of two groups read in one call are counted apart, and the memory of one device is
// not rounded.
func TestInfoCountsTheDevicesOfEachGroupApart(t *testing.T) {
	e := newEnv(t)
	one, two := e.create(t, "apart-one"), e.create(t, "apart-two")
	model := e.devicesOf(t, one)
	agent := e.addAgent(t, two, "apart-agent", agentKind{schedulable: true, alive: true})
	err := pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error {
		f := &deviceFixture{t: t, tx: tx}
		for range 3 {
			id := f.device(agent, uuid.Nil, smallDevice, false)
			f.exec(`UPDATE agent_devices SET memory = 1.5 WHERE id = @id`, pgx.NamedArgs{"id": id})
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := e.store.Info(e.admin, []entity.ResourceGroupID{one.ID, two.ID})
	if err != nil || len(got.Successes) != 2 {
		t.Fatalf("info = %+v, %v", got, err)
	}
	for _, info := range got.Successes {
		switch d := info.Devices; info.ID {
		case one.ID:
			if len(d) != 2 || d[1].DeviceModelID == nil || d[1].DeviceModelID.UUID() != model || d[1].Total != 6 {
				t.Errorf("first group = %+v, want its own devices", d)
			}
		case two.ID:
			if len(d) != 1 || d[0].Memory != "1.5" || d[0].Total != 3 || d[0].Free != 3 {
				t.Errorf("second group = %+v, want 3 devices of 1.5 bytes", d)
			}
		}
	}
}
