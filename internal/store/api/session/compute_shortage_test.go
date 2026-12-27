package sessionstore_test

import (
	"reflect"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// deviceSet is count devices of one model of memory GiB each.
type deviceSet struct {
	model  devicemodelentity.DeviceModelID
	count  int
	memory int64
}

func (e *env) newModel(t *testing.T, name string, memory int64) devicemodelentity.DeviceModelID {
	t.Helper()
	var model uuid.UUID
	e.Scan(t, &model, `INSERT INTO device_models (display_name, memory) VALUES (@p1, @p2) RETURNING id`, pgx.NamedArgs{"p1": name, "p2": memory << 30})
	return entity.NewID[devicemodelentity.Kind](model)
}

// devicesAgent is an agent of the group with the cpu and the devices.
func (e *env) devicesAgent(t *testing.T, cpu string, sets ...deviceSet) uuid.UUID {
	t.Helper()
	agent := e.Agent(t, e.Group, "x86_64", map[uuid.UUID]string{e.CPU: cpu})
	var total int64
	for _, s := range sets {
		total += int64(s.count) * (s.memory << 30)
		e.Exec(t, `INSERT INTO agent_devices (agent_id, device_model_id, driver, pool, device_name, memory, shareable)
			SELECT @p1, @p2, 'gpu.nvidia.com', 'p', uuid_generate_v7()::text, @p3, true FROM generate_series(1, @p4::int)`,
			pgx.NamedArgs{"p1": agent, "p2": s.model.UUID(), "p3": s.memory << 30, "p4": s.count})
	}
	if len(sets) > 0 {
		e.Exec(t, `INSERT INTO agent_resources (agent_id, resource_slot_type_id, capacity) VALUES (@p1, @p2, @p3)`,
			pgx.NamedArgs{"p1": agent, "p2": e.CudaMem, "p3": total})
	}
	return agent
}

// askedKernel is one kernel of a computation: its GPU input and the model it chooses.
type askedKernel struct {
	gpu   session.SlotInput
	model *devicemodelentity.DeviceModelID
}

// shortage computes a single-node session of the kernels, each with cpu, and returns the
// reductions of the first.
func (e *env) shortage(t *testing.T, cpu string, kernels ...askedKernel) ([]session.SlotInput, []session.DeviceShortage) {
	t.Helper()
	in := e.computeGPU(session.SingleNode, make([][]session.SlotInput, len(kernels))...)
	for i, k := range kernels {
		in.Kernels[i].Resources = []session.SlotInput{slot("cpu", cpu), k.gpu}
		in.Kernels[i].DeviceModelID = k.model
	}
	fits, err := e.store.ComputeSchedule(e.admin, in)
	if err != nil {
		t.Fatal(err)
	}
	if fits[0].Success {
		t.Fatalf("fits = %+v, want the kernels not to fit", fits)
	}
	return fits[0].RequiredReduction, fits[0].RequiredDeviceReduction
}

func devicesOf(n string) session.SlotInput { return slot("cuda.device", n) }

// A share a larger device of the node holds is not short of cuda.mem.
func TestShortageOfAShareOnANodeOfSeveralMemories(t *testing.T) {
	e := newEnv(t)
	small, large := e.newModel(t, "A100", 40), e.newModel(t, "H100", 80)
	e.devicesAgent(t, "4", deviceSet{small, 8, 40}, deviceSet{large, 1, 80})
	slots, devices := e.shortage(t, "8", askedKernel{gpu: slot("cuda.mem", "53687091200")})
	if want := []session.SlotInput{slot("cpu", "4.000000")}; !reflect.DeepEqual(slots, want) || devices != nil {
		t.Errorf("reduction = %+v, %+v, want the cpu alone", slots, devices)
	}
}

// Kernels of two models the node has are not short of devices.
func TestShortageOfKernelsOfTwoModelsTheNodeHas(t *testing.T) {
	e := newEnv(t)
	h100, a100 := e.newModel(t, "H100", 80), e.newModel(t, "A100", 40)
	e.devicesAgent(t, "4", deviceSet{h100, 2, 80}, deviceSet{a100, 2, 40})
	slots, devices := e.shortage(t, "4", askedKernel{devicesOf("2"), &h100}, askedKernel{devicesOf("2"), &a100})
	if want := []session.SlotInput{slot("cpu", "4.000000")}; !reflect.DeepEqual(slots, want) || devices != nil {
		t.Errorf("reduction = %+v, %+v, want the cpu alone", slots, devices)
	}
}

// A node with no GPU is short of each model by the devices of the kernels that chose it.
func TestShortageOfANodeWithNoGPU(t *testing.T) {
	e := newEnv(t)
	h100, a100 := e.newModel(t, "H100", 80), e.newModel(t, "A100", 40)
	off := e.devicesAgent(t, "64", deviceSet{h100, 1, 80}, deviceSet{a100, 1, 40})
	e.Exec(t, `UPDATE agents SET schedulable = false WHERE id = @p1`, pgx.NamedArgs{"p1": off})
	e.devicesAgent(t, "64")
	slots, devices := e.shortage(t, "1", askedKernel{devicesOf("2"), &h100}, askedKernel{devicesOf("3"), &a100})
	if want := []session.DeviceShortage{{DeviceModelID: &h100, Devices: 2}, {DeviceModelID: &a100, Devices: 3}}; !reflect.DeepEqual(devices, want) {
		t.Errorf("devices = %+v, want %+v", devices, want)
	}
	if want := []session.SlotInput{slot("cuda_devices", "5.000000")}; !reflect.DeepEqual(slots, want) {
		t.Errorf("slots = %+v, want %+v", slots, want)
	}
}

// A kernel of no model that another model holds adds nothing to the model that is short.
func TestShortageOfAKernelOfNoModelBesideAChosenOne(t *testing.T) {
	e := newEnv(t)
	h100, a100 := e.newModel(t, "H100", 80), e.newModel(t, "A100", 40)
	e.devicesAgent(t, "64", deviceSet{h100, 2, 80}, deviceSet{a100, 1, 40})
	slots, devices := e.shortage(t, "1", askedKernel{devicesOf("4"), &h100}, askedKernel{gpu: devicesOf("1")})
	if want := []session.DeviceShortage{{DeviceModelID: &h100, Devices: 2}}; !reflect.DeepEqual(devices, want) {
		t.Errorf("devices = %+v, want %+v", devices, want)
	}
	// 2 more devices of 80 GiB and 40 GiB of the other kernel over the 200 GiB of the node.
	want := []session.SlotInput{slot("cuda.mem", "171798691840.000000"), slot("cuda_devices", "2.000000")}
	if !reflect.DeepEqual(slots, want) {
		t.Errorf("slots = %+v, want %+v", slots, want)
	}
}

// A kernel of no model has no model to list on nodes with no device.
func TestShortageOfAKernelOfNoModelOnANodeWithNoGPU(t *testing.T) {
	e := newEnv(t)
	h100 := e.newModel(t, "H100", 80)
	off := e.devicesAgent(t, "64", deviceSet{h100, 1, 80})
	e.Exec(t, `UPDATE agents SET schedulable = false WHERE id = @p1`, pgx.NamedArgs{"p1": off})
	e.devicesAgent(t, "64")
	slots, devices := e.shortage(t, "1", askedKernel{gpu: devicesOf("1")})
	if want := []session.SlotInput{slot("cuda_devices", "1.000000")}; !reflect.DeepEqual(slots, want) || devices != nil {
		t.Errorf("reduction = %+v, %+v, want the devices and no model", slots, devices)
	}
}
