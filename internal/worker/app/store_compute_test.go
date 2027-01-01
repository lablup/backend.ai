package app_test

import (
	"context"
	"net/netip"
	"reflect"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	sessionstore "github.com/lablup/backend.ai/internal/store/api/session"
	"github.com/lablup/backend.ai/internal/store/api/session/sessionstoretest"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
	workersession "github.com/lablup/backend.ai/internal/store/worker/session"
)

// storeComputeEnv is the session store of the API server on the rows of a world.
type storeComputeEnv struct {
	*sessionstoretest.World
	store *sessionstore.Store
	admin context.Context
}

func newStoreComputeEnv(t *testing.T) *storeComputeEnv {
	t.Helper()
	pool := migrationtest.New(t)
	store := newSessionStore(t, pool, storeDropWake{})
	world := sessionstoretest.New(t, pool)
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](world.User), Role: rbac.Superadmin}
	return &storeComputeEnv{World: world, store: store, admin: requestctx.WithActor(ctx, requestctx.UserActor(u, u))}
}

// newSessionStore is the session store of the API server, which tells wake after a commit.
func newSessionStore(t *testing.T, pool *pgxpool.Pool, wake standard.Waker) *sessionstore.Store {
	t.Helper()
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	store, err := sessionstore.New(sessionstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: storeDropAudit{}, Positions: writepos.New()},
		Graph:    graph.New(),
		History:  history.New(),
		Wakeup:   wake,
	})
	if err != nil {
		t.Fatal(err)
	}
	return store
}

// computeGPU is a compute schedule of one kernel per list of GPU inputs, each asking the cpu too.
func (e *storeComputeEnv) computeGPU(mode session.ClusterMode, kernels ...[]session.SlotInput) session.ComputeInput {
	in := session.ComputeInput{
		ProjectID: entity.NewID[entity.ProjectKind](e.Project), ResourceGroupID: entity.NewID[entity.ResourceGroupKind](e.Group),
		ClusterMode: mode,
	}
	image := entity.NewID[entity.ImageKind](e.Image)
	for _, k := range kernels {
		in.Kernels = append(in.Kernels, session.ComputeKernel{ImageID: &image, Resources: append([]session.SlotInput{storeSlot("cpu", "1")}, k...)})
	}
	return in
}

func storeSlot(name, quantity string) session.SlotInput {
	return session.SlotInput{SlotName: name, Quantity: quantity}
}

// createAndPlace creates the session of the kernels of in and places it with the worker. It
// returns the agent and the device model recorded on each kernel.
func (e *storeComputeEnv) createAndPlace(t *testing.T, name string, in session.ComputeInput) (agents []uuid.UUID, models []*devicemodelentity.DeviceModelID) {
	t.Helper()
	k := in.Kernels[0]
	create := session.CreateInput{
		ProjectID: in.ProjectID, Name: &name, ResourceGroupID: &in.ResourceGroupID, ClusterMode: &in.ClusterMode,
		ClusterSize: new(int32(len(in.Kernels))),
		KernelGroup: session.KernelGroupInput{ImageID: k.ImageID, Resources: k.Resources, DeviceModelID: k.DeviceModelID},
	}
	s, err := e.store.Create(e.admin, create)
	if err != nil {
		t.Fatal(err)
	}
	wake, err := wakeup.New(e.Pool, wakeup.Options{})
	if err != nil {
		t.Fatal(err)
	}
	secrets, err := secretcol.Config{}.Pool()
	if err != nil {
		t.Fatal(err)
	}
	worker, err := workersession.New(e.Pool, wake, secrets, workersession.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var schedule session.Transition
	for _, tr := range session.Transitions() {
		if tr.Phase == session.PhaseSchedule && tr.From == session.StatePending {
			schedule = tr
		}
	}
	if _, err := worker.Apply(requestctx.WithActor(t.Context(), requestctx.WorkerActor()), schedule, []entity.SessionID{s.ID}, 0); err != nil {
		t.Fatal(err)
	}
	rows, err := e.Pool.Query(t.Context(), `SELECT agent_id, COALESCE(device_model_id, '00000000-0000-0000-0000-000000000000') FROM kernels WHERE session_id = $1 ORDER BY local_rank, id`, s.ID.UUID())
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var agent *uuid.UUID
		var model uuid.UUID
		if err := rows.Scan(&agent, &model); err != nil {
			t.Fatal(err)
		}
		if agent == nil {
			t.Fatalf("%s: a kernel is not placed", name)
		}
		agents = append(agents, *agent)
		var m *devicemodelentity.DeviceModelID
		if model != uuid.Nil {
			id := entity.NewID[devicemodelentity.Kind](model)
			m = &id
		}
		models = append(models, m)
	}
	return agents, models
}

// agentWithID is an alive agent of the group under the id, with one device of the model.
func (e *storeComputeEnv) agentWithID(t *testing.T, id uuid.UUID, model devicemodelentity.DeviceModelID) {
	t.Helper()
	args := pgx.NamedArgs{"p1": id, "p2": e.Group, "p3": e.CPU, "p4": e.CudaMem, "p5": model.UUID(), "p6": int64(80) << 30}
	e.Exec(t, `INSERT INTO agents (id, name, resource_group_id, version, architecture) VALUES (@p1, 'agent-'||@p1::uuid::text, @p2, '1', 'x86_64')`, args)
	e.Exec(t, `INSERT INTO runtime_objects (external_kind, external_id, target_type, target_id, observed_state, observed_at, observed)
		VALUES ('node', 'agent-'||@p1::uuid::text, 'agent', @p1::uuid, 'alive', now(), '{}')`, args)
	e.Exec(t, `INSERT INTO agent_resources (agent_id, resource_slot_type_id, capacity) VALUES (@p1, @p3, 64), (@p1, @p4, @p6)`, args)
	e.Exec(t, `INSERT INTO agent_devices (agent_id, device_model_id, driver, pool, device_name, memory, shareable)
		VALUES (@p1, @p5, 'gpu.nvidia.com', 'p', @p1::uuid::text, @p6, true)`, args)
}

// The computation and the placement of the worker pick the same agent and device model, one
// session after another.
func TestComputeScheduleAndThePlacementPickTheSameAgentAndModel(t *testing.T) {
	t.Parallel()
	e := newStoreComputeEnv(t)
	e.ProvisionUser(t)
	h100 := e.ModelAgent(t, "H100", 4, 80)
	e.ModelAgent(t, "A100", 2, 40)
	devices, share := storeSlot("cuda.device", "1"), storeSlot("cuda.shares", "2")
	for i, tc := range []struct {
		mode    session.ClusterMode
		model   *devicemodelentity.DeviceModelID
		kernels int
		gpu     session.SlotInput
	}{
		{session.SingleNode, nil, 1, devices},
		{session.SingleNode, &h100, 1, devices},
		{session.SingleNode, nil, 1, share},
		{session.MultiNode, nil, 3, devices},
	} {
		kernels := make([][]session.SlotInput, tc.kernels)
		for j := range kernels {
			kernels[j] = []session.SlotInput{tc.gpu}
		}
		in := e.computeGPU(tc.mode, kernels...)
		for j := range in.Kernels {
			in.Kernels[j].DeviceModelID = tc.model
		}
		fits, err := e.store.ComputeSchedule(e.admin, in)
		if err != nil {
			t.Fatal(err)
		}
		agents, models := e.createAndPlace(t, "parity"+string(rune('a'+i)), in)
		for j, f := range fits {
			if !f.Success || !reflect.DeepEqual(f.DeviceModelID, models[j]) {
				t.Errorf("case %d kernel %d: computed %v with %v, placed on %v with %v", i, j, f.Success, f.DeviceModelID, agents[j], models[j])
				continue
			}
			// Each model is on one agent, so the model of the computation names its agent.
			var holds bool
			if err := e.Pool.QueryRow(t.Context(), `SELECT EXISTS (SELECT 1 FROM agent_devices WHERE agent_id = $1 AND device_model_id = $2)`, agents[j], f.DeviceModelID.UUID()).Scan(&holds); err != nil {
				t.Fatal(err)
			}
			if !holds {
				t.Errorf("case %d kernel %d: placed on %v, which has no device of %v", i, j, agents[j], f.DeviceModelID)
			}
		}
	}
}

// A computation of a device model answers whether a device of it is free, and how many devices
// of it are short when none is.
func TestComputeScheduleOfADeviceModel(t *testing.T) {
	t.Parallel()
	e := newStoreComputeEnv(t)
	e.ProvisionUser(t)
	h100 := e.ModelAgent(t, "H100", 2, 80)
	e.ModelAgent(t, "A100", 4, 40)
	compute := func(n string, model *devicemodelentity.DeviceModelID) session.KernelFit {
		t.Helper()
		in := e.computeGPU(session.SingleNode, []session.SlotInput{storeSlot("cuda.device", n)})
		in.Kernels[0].DeviceModelID = model
		fits, err := e.store.ComputeSchedule(e.admin, in)
		if err != nil {
			t.Fatal(err)
		}
		return fits[0]
	}
	if f := compute("2", &h100); !f.Success || f.DeviceModelID == nil || *f.DeviceModelID != h100 || f.RequiredDeviceReduction != nil {
		t.Errorf("2 free H100 = %+v, want to fit on H100", f)
	}
	f := compute("4", &h100)
	if want := []session.DeviceShortage{{DeviceModelID: &h100, Devices: 2}}; f.Success || f.DeviceModelID != nil || !reflect.DeepEqual(f.RequiredDeviceReduction, want) {
		t.Errorf("4 H100 of 2 = %+v, want 2 short", f)
	}
	in := e.computeGPU(session.SingleNode, []session.SlotInput{storeSlot("cuda.device", "2")})
	in.Kernels[0].DeviceModelID = &h100
	e.createAndPlace(t, "holder", in)
	f = compute("1", &h100)
	if want := []session.DeviceShortage{{DeviceModelID: &h100, Devices: 1}}; f.Success || !reflect.DeepEqual(f.RequiredDeviceReduction, want) {
		t.Errorf("1 H100 with all held = %+v, want 1 short", f)
	}
	// With no model, every model of the nodes is listed.
	if f := compute("6", nil); f.Success || len(f.RequiredDeviceReduction) != 2 {
		t.Errorf("6 devices of no model = %+v, want a shortage of each model", f)
	}
}

// The computation takes the agents in the order of the placement, whatever order they are read in.
func TestComputeScheduleTakesTheAgentThePlacementTakes(t *testing.T) {
	t.Parallel()
	e := newStoreComputeEnv(t)
	h100, a100 := e.NewModel(t, "H100", 80), e.NewModel(t, "A100", 80)
	// The higher id goes in first.
	high := uuid.MustParse("ffffffff-0000-7000-8000-000000000000")
	low := uuid.MustParse("00000000-0000-7000-8000-000000000001")
	e.agentWithID(t, high, h100)
	e.agentWithID(t, low, a100)

	in := e.computeGPU(session.SingleNode, []session.SlotInput{storeSlot("cuda.device", "1")})
	fits, err := e.store.ComputeSchedule(e.admin, in)
	if err != nil {
		t.Fatal(err)
	}
	agents, models := e.createAndPlace(t, "ordered", in)
	if !slices.Equal(agents, []uuid.UUID{low}) || fits[0].DeviceModelID == nil || *fits[0].DeviceModelID != *models[0] || *models[0] != a100 {
		t.Errorf("computed %v, placed %v on %v, want the A100 of the lower id", fits[0].DeviceModelID, models, agents)
	}
}
