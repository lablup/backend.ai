package sessionstore_test

import (
	"reflect"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

const gib = "1073741824"

// computeGPU is a compute schedule of one kernel that asks the cpu and the GPU inputs.
func (e *env) computeGPU(mode session.ClusterMode, kernels ...[]session.SlotInput) session.ComputeInput {
	in := e.compute(mode, "1")
	in.Kernels = nil
	image := entity.NewID[entity.ImageKind](e.Image)
	for _, k := range kernels {
		in.Kernels = append(in.Kernels, session.ComputeKernel{ImageID: &image, Resources: append([]session.SlotInput{{SlotName: "cpu", Quantity: "1"}}, k...)})
	}
	return in
}

func slot(name, quantity string) session.SlotInput {
	return session.SlotInput{SlotName: name, Quantity: quantity}
}

// A request of shares is cuda.mem of the unit of the group (2 GiB by default) and fits an agent
// that has the memory and a device that holds the share.
func TestComputeScheduleOfSharesAsksForTheMemoryOfTheUnit(t *testing.T) {
	e := newEnv(t)
	e.GPUAgent(t, e.Group, 2, "42949672960")
	fits, err := e.store.ComputeSchedule(e.admin, e.computeGPU(session.SingleNode, []session.SlotInput{slot("cuda.shares", "2")}))
	if err != nil || len(fits) != 1 || !fits[0].Success {
		t.Fatalf("fits = %+v, %v, want 2 shares to fit", fits, err)
	}
	want := []session.SlotInput{slot("cpu", "1"), slot("cuda.mem", "4294967296")}
	if !reflect.DeepEqual(fits[0].Resources, want) {
		t.Errorf("resources = %+v, want %+v", fits[0].Resources, want)
	}
}

func TestComputeScheduleUsesTheShareUnitOfTheSchedulingProfile(t *testing.T) {
	e := newEnv(t)
	e.GPUAgent(t, e.Group, 1, "42949672960")
	e.Exec(t, `UPDATE scheduling_profiles SET cuda_share_unit_memory = 10737418240 WHERE id = @p1`, pgx.NamedArgs{"p1": e.Profile})
	e.Exec(t, `UPDATE resource_groups SET scheduling_profile_id = @p1 WHERE id = @p2`, pgx.NamedArgs{"p1": e.Profile, "p2": e.Group})
	fits, err := e.store.ComputeSchedule(e.admin, e.computeGPU(session.SingleNode, []session.SlotInput{slot("cuda.shares", "5")}))
	if err != nil || len(fits) != 1 || fits[0].Success {
		t.Fatalf("fits = %+v, %v, want 5 shares of 10 GiB, 50 GiB, over a device of 40 GiB, not to fit", fits, err)
	}
	if want := slot("cuda.mem", "53687091200"); fits[0].Resources[1] != want {
		t.Errorf("resources = %+v, want %+v", fits[0].Resources, want)
	}
}

// A share over the memory of one device does not fit though the memory of the agent covers it.
func TestComputeScheduleRefusesAShareOverOneDevice(t *testing.T) {
	e := newEnv(t)
	e.GPUAgent(t, e.Group, 2, "42949672960")
	fits, err := e.store.ComputeSchedule(e.admin, e.computeGPU(session.SingleNode, []session.SlotInput{slot("cuda.mem", "53687091200")}))
	if err != nil || fits[0].Success {
		t.Fatalf("fits = %+v, %v, want a share of 50 GiB not to fit devices of 40 GiB", fits, err)
	}
	want := []session.SlotInput{slot("cuda.mem", "10737418240.000000")}
	if !reflect.DeepEqual(fits[0].RequiredReduction, want) {
		t.Errorf("reduction = %+v, want the excess of 10 GiB over one device", fits[0].RequiredReduction)
	}
}

// Whole devices need that many free devices of the agent, and take the memory of the devices.
func TestComputeScheduleOfWholeDevices(t *testing.T) {
	e := newEnv(t)
	e.GPUAgent(t, e.Group, 4, "42949672960")
	fits, err := e.store.ComputeSchedule(e.admin, e.computeGPU(session.SingleNode, []session.SlotInput{slot("cuda.device", "4")}))
	if err != nil || !fits[0].Success {
		t.Fatalf("fits = %+v, %v, want 4 devices to fit an agent of 4", fits, err)
	}
	fits, err = e.store.ComputeSchedule(e.admin, e.computeGPU(session.SingleNode, []session.SlotInput{slot("cuda.device", "5")}))
	if err != nil || fits[0].Success {
		t.Fatalf("fits = %+v, %v, want 5 devices not to fit an agent of 4", fits, err)
	}
	if want := []session.SlotInput{slot("cuda.mem", "42949672960.000000"), slot("cuda_devices", "1.000000")}; !reflect.DeepEqual(fits[0].RequiredReduction, want) {
		t.Errorf("reduction = %+v, want %+v: the bytes of one device and the one device, apart", fits[0].RequiredReduction, want)
	}
	fits, err = e.store.ComputeSchedule(e.admin, e.computeGPU(session.MultiNode, []session.SlotInput{slot("cuda.device", "3")}, []session.SlotInput{slot("cuda.device", "3")}))
	if err != nil || !fits[0].Success || fits[1].Success {
		t.Fatalf("fits = %+v, %v, want the first kernel of 3 devices to take them and the second not to fit", fits, err)
	}
}

func TestComputeScheduleOfAGPUDoesNotFitAnAgentWithoutOne(t *testing.T) {
	e := newEnv(t)
	e.Agent(t, e.Group, "x86_64", map[uuid.UUID]string{e.CPU: "8"})
	for name, in := range map[string][]session.SlotInput{
		"shares": {slot("cuda.shares", "1")}, "devices": {slot("cuda.device", "1")}, "memory": {slot("cuda.mem", gib)},
	} {
		fits, err := e.store.ComputeSchedule(e.admin, e.computeGPU(session.SingleNode, in))
		if err != nil || fits[0].Success {
			t.Errorf("%s: fits = %+v, %v, want a node without a GPU not to take the session", name, fits, err)
		}
	}
}

// The inputs that cannot be combined are refused.
func TestComputeScheduleRefusesMoreThanOneGPUInput(t *testing.T) {
	e := newEnv(t)
	e.GPUAgent(t, e.Group, 2, "42949672960")
	_, err := e.store.ComputeSchedule(e.admin, e.computeGPU(session.SingleNode, []session.SlotInput{slot("cuda.shares", "1"), slot("cuda.device", "1")}))
	wantKind(t, err, errcode.InvalidInput)
}

// A create stores the memory of the shares as cuda.mem, and the whole devices on the kernel group
// with a cuda.mem of 0. A create that combines the inputs writes nothing.
func TestCreateStoresTheGPUAsMemoryAndDevices(t *testing.T) {
	e := newEnv(t)
	user := entity.RuntimeID{Type: entity.UserKind{}.Type(), UUID: e.User}
	domain := entity.RuntimeID{Type: entity.DomainKind{}.Type(), UUID: e.Domain}
	if err := pgx.BeginFunc(t.Context(), e.Pool, func(tx pgx.Tx) error {
		return graph.New().ProvisionIn(t.Context(), tx, user, []entity.RuntimeID{domain})
	}); err != nil {
		t.Fatal(err)
	}
	image := entity.NewID[entity.ImageKind](e.Image)
	create := func(name string, gpu ...session.SlotInput) (session.Session, error) {
		return e.store.Create(e.admin, session.CreateInput{
			ProjectID: entity.NewID[entity.ProjectKind](e.Project), Name: &name,
			ResourceGroupID: ptr(entity.NewID[entity.ResourceGroupKind](e.Group)),
			KernelGroup:     session.KernelGroupInput{ImageID: &image, Resources: append([]session.SlotInput{slot("cpu", "1")}, gpu...)},
		})
	}
	read := func(id entity.SessionID) (devices int32, requested map[string]string) {
		requested = map[string]string{}
		e.Scan2(t, &devices, `SELECT cuda_devices FROM kernel_groups WHERE session_id = @p1`, pgx.NamedArgs{"p1": id.UUID()})
		rows, err := e.Pool.Query(t.Context(), `SELECT t.slot_name, a.requested::text FROM resource_allocations a
			JOIN kernels k ON k.id = a.kernel_id JOIN resource_slot_types t ON t.id = a.resource_slot_type_id WHERE k.session_id = $1`, id.UUID())
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var n, q string
			if err := rows.Scan(&n, &q); err != nil {
				t.Fatal(err)
			}
			requested[n] = q
		}
		return devices, requested
	}

	s, err := create("shares", slot("cuda.shares", "1.5"))
	if err != nil {
		t.Fatal(err)
	}
	devices, requested := read(s.ID)
	if devices != 0 || requested["cuda.mem"] != "3221225472.000000" || len(requested) != 2 {
		t.Errorf("shares: devices = %d, requested = %v, want 3 GiB of cuda.mem and no devices", devices, requested)
	}

	s, err = create("devices", slot("cuda.device", "2"))
	if err != nil {
		t.Fatal(err)
	}
	devices, requested = read(s.ID)
	if devices != 2 || requested["cuda.mem"] != "0.000000" {
		t.Errorf("devices: devices = %d, requested = %v, want 2 devices and cuda.mem 0", devices, requested)
	}

	if _, err := create("both", slot("cuda.shares", "1"), slot("cuda.device", "1")); err == nil {
		t.Error("shares and device were accepted")
	} else {
		wantKind(t, err, errcode.InvalidInput)
	}
	var n int
	if err := e.Pool.QueryRow(t.Context(), `SELECT count(*) FROM sessions WHERE name = 'both'`).Scan(&n); err != nil || n != 0 {
		t.Errorf("sessions named both = %d, %v, want none", n, err)
	}
}

func ptr[T any](v T) *T { return &v }
