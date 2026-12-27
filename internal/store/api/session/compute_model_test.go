package sessionstore_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
	workersession "github.com/lablup/backend.ai/internal/store/worker/session"
)

// modelAgent is an agent of the group with count devices of a new model of memory GiB each; it
// returns the model.
func (e *env) modelAgent(t *testing.T, name string, count int, memory int64) devicemodelentity.DeviceModelID {
	t.Helper()
	bytes := memory << 30
	var model uuid.UUID
	e.Scan(t, &model, `INSERT INTO device_models (display_name, memory) VALUES (@p1, @p2) RETURNING id`, pgx.NamedArgs{"p1": name, "p2": bytes})
	agent := e.Agent(t, e.Group, "x86_64", map[uuid.UUID]string{e.CPU: "64"})
	e.Exec(t, `INSERT INTO agent_resources (agent_id, resource_slot_type_id, capacity) VALUES (@p1, @p2, @p3::numeric * @p4)`,
		pgx.NamedArgs{"p1": agent, "p2": e.CudaMem, "p3": bytes, "p4": count})
	e.Exec(t, `INSERT INTO agent_devices (agent_id, device_model_id, driver, pool, device_name, memory, shareable)
		SELECT @p1, @p2, 'gpu.nvidia.com', 'p', uuid_generate_v7()::text, @p3, true FROM generate_series(1, @p4::int)`,
		pgx.NamedArgs{"p1": agent, "p2": model, "p3": bytes, "p4": count})
	return entity.NewID[devicemodelentity.Kind](model)
}

// createAndPlace creates the session of the kernels of in and places it with the worker. It
// returns the agent and the device model recorded on each kernel.
func (e *env) createAndPlace(t *testing.T, name string, in session.ComputeInput) (agents []uuid.UUID, models []*devicemodelentity.DeviceModelID) {
	t.Helper()
	k := in.Kernels[0]
	create := session.CreateInput{
		ProjectID: in.ProjectID, Name: &name, ResourceGroupID: &in.ResourceGroupID, ClusterMode: &in.ClusterMode,
		ClusterSize: ptr(int32(len(in.Kernels))),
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

// provisionUser lets the sessions of the user be created.
func (e *env) provisionUser(t *testing.T) {
	t.Helper()
	user := entity.RuntimeID{Type: entity.UserKind{}.Type(), UUID: e.User}
	domain := entity.RuntimeID{Type: entity.DomainKind{}.Type(), UUID: e.Domain}
	if err := pgx.BeginFunc(t.Context(), e.Pool, func(tx pgx.Tx) error {
		return graph.New().ProvisionIn(t.Context(), tx, user, []entity.RuntimeID{domain})
	}); err != nil {
		t.Fatal(err)
	}
}

// The computation and the placement of the worker pick the same agent and device model, one
// session after another.
func TestComputeScheduleAndThePlacementPickTheSameAgentAndModel(t *testing.T) {
	e := newEnv(t)
	e.provisionUser(t)
	h100 := e.modelAgent(t, "H100", 4, 80)
	e.modelAgent(t, "A100", 2, 40)
	devices, share := slot("cuda.device", "1"), slot("cuda.shares", "2")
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
		var outcomes []session.FitOutcome
		if err := pgx.BeginFunc(t.Context(), e.Pool, func(tx pgx.Tx) (err error) {
			outcomes, err = e.store.ComputeOutcomes(e.admin, tx, in)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		fits, err := e.store.ComputeSchedule(e.admin, in)
		if err != nil {
			t.Fatal(err)
		}
		agents, models := e.createAndPlace(t, "parity"+string(rune('a'+i)), in)
		for j, f := range fits {
			if !f.Success || outcomes[j].Node != agents[j] || !reflect.DeepEqual(f.DeviceModelID, models[j]) {
				t.Errorf("case %d kernel %d: computed %v on %v with %v, placed on %v with %v", i, j, f.Success, outcomes[j].Node, f.DeviceModelID, agents[j], models[j])
			}
		}
	}
}

// A computation of a device model answers whether a device of it is free, and how many devices
// of it are short when none is.
func TestComputeScheduleOfADeviceModel(t *testing.T) {
	e := newEnv(t)
	e.provisionUser(t)
	h100 := e.modelAgent(t, "H100", 2, 80)
	e.modelAgent(t, "A100", 4, 40)
	compute := func(n string, model *devicemodelentity.DeviceModelID) session.KernelFit {
		t.Helper()
		in := e.computeGPU(session.SingleNode, []session.SlotInput{slot("cuda.device", n)})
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
	in := e.computeGPU(session.SingleNode, []session.SlotInput{slot("cuda.device", "2")})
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

// A device model is refused as a create refuses it.
func TestComputeScheduleRefusesADeviceModelAsACreateDoes(t *testing.T) {
	e := newEnv(t)
	e.provisionUser(t)
	model := e.modelAgent(t, "H100", 2, 80)
	unknown := entity.NewID[devicemodelentity.Kind](uuid.Must(uuid.NewV7()))
	for name, tc := range map[string]struct {
		model *devicemodelentity.DeviceModelID
		gpu   []session.SlotInput
	}{
		"no GPU request": {&model, nil},
		"unknown model":  {&unknown, []session.SlotInput{slot("cuda.device", "1")}},
	} {
		in := e.computeGPU(session.SingleNode, tc.gpu)
		in.Kernels[0].DeviceModelID = tc.model
		_, computed := e.store.ComputeSchedule(e.admin, in)
		k := in.Kernels[0]
		_, created := e.store.Create(e.admin, session.CreateInput{
			ProjectID: in.ProjectID, ResourceGroupID: &in.ResourceGroupID,
			KernelGroup: session.KernelGroupInput{ImageID: k.ImageID, Resources: k.Resources, DeviceModelID: k.DeviceModelID},
		})
		var c, w *errcode.Error
		if !errors.As(computed, &c) || !errors.As(created, &w) || c.Msg != w.Msg || c.Kind != w.Kind {
			t.Errorf("%s: compute = %v, create = %v, want the same error", name, computed, created)
		}
	}
}
