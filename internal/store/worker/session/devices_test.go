package workersession_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
	workersession "github.com/lablup/backend.ai/internal/store/worker/session"
	"github.com/lablup/backend.ai/internal/store/worker/session/sessiontest"
)

const deviceMemory = int64(80) << 30

// devices is a running kernel on an agent; a test adds the devices of the agents.
type devices struct {
	e      *sessiontest.Env
	s      *workersession.Store
	kernel uuid.UUID
	models map[string]uuid.UUID
	at     time.Time
}

func newDevices(t *testing.T) *devices {
	t.Helper()
	e := sessiontest.New(t, dbtest.New(t))
	e.AddAgent(agentA(), e.GroupA, 16)
	_, kernel := e.AddSession(e.GroupA, "a")
	if _, err := e.Pool.Exec(t.Context(), `UPDATE kernels SET state = 'running', agent_id = $2, started_at = now() WHERE id = $1`, kernel, agentA()); err != nil {
		t.Fatal(err)
	}
	e.Observe(kernel, "running", "{}")
	return &devices{e: e, s: newStore(t, e), kernel: kernel, models: map[string]uuid.UUID{}, at: time.Now()}
}

// add adds a device of the model to the agent; an empty model is a device with no model name.
func (d *devices) add(agent uuid.UUID, name, model string, memory int64) uuid.UUID {
	d.e.T.Helper()
	id := uuid.Must(uuid.NewV7())
	var modelID *uuid.UUID
	d.e.Tx(func(tx pgx.Tx) {
		if model != "" {
			key := fmt.Sprintf("%s/%d", model, memory)
			m, ok := d.models[key]
			if !ok {
				m = uuid.Must(uuid.NewV7())
				d.models[key] = m
				d.e.Exec(tx, `INSERT INTO device_models (id, display_name, memory) VALUES (@p1, @p2, @p3)`, pgx.NamedArgs{"p1": m, "p2": model, "p3": memory})
			}
			modelID = &m
		}
		d.e.Exec(tx, `INSERT INTO agent_devices (id, agent_id, device_model_id, device_uuid, driver, pool, device_name, memory)
			VALUES (@p1, @p2, @p3, @p4, 'gpu.nvidia.com', 'node-a', @p5, @p6)`,
			pgx.NamedArgs{"p1": id, "p2": agent, "p3": modelID, "p4": "GPU-" + id.String(), "p5": name, "p6": memory})
	})
	return id
}

// model returns the device model and the memory of a kernel filled by devices of the model.
func (d *devices) model(model string) string {
	return fmt.Sprintf("%s %d", d.models[fmt.Sprintf("%s/%d", model, deviceMemory)], deviceMemory)
}

func allocated(share *int64, names ...string) *session.KernelAllocation {
	out := &session.KernelAllocation{}
	for _, n := range names {
		out.Devices = append(out.Devices, session.AllocatedDevice{Driver: "gpu.nvidia.com", Pool: "node-a", Name: n, SharedMemory: share})
	}
	return out
}

// observe records a newer report of the running kernel on the agent.
func (d *devices) observe(agent uuid.UUID, a *session.KernelAllocation) {
	d.e.T.Helper()
	d.at = d.at.Add(time.Second)
	id := entity.NewID[entity.AgentKind](agent)
	_, err := d.s.RecordObservations(workerCtx(d.e.T), []session.KernelReport{{
		Name: d.kernel.String(), State: session.ObservedRunning, AgentID: &id, At: d.at, Allocation: a,
	}})
	if err != nil {
		d.e.T.Fatal(err)
	}
}

// recorded returns "<agent device id> <memory>" of the devices of the kernel, sorted.
func (d *devices) recorded() []string {
	d.e.T.Helper()
	rows, err := d.e.Pool.Query(d.e.T.Context(), `SELECT agent_device_id::text || ' ' || memory::bigint::text FROM kernel_devices WHERE kernel_id = $1`, d.kernel)
	if err != nil {
		d.e.T.Fatal(err)
	}
	got, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		d.e.T.Fatal(err)
	}
	slices.Sort(got)
	return got
}

func devicesWith(memory int64, ids ...uuid.UUID) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, fmt.Sprintf("%s %d", id, memory))
	}
	slices.Sort(out)
	return out
}

// filled returns the device model and device memory of the kernel, "-" for an empty one.
func (d *devices) filled() string {
	d.e.T.Helper()
	var got string
	err := d.e.Pool.QueryRow(d.e.T.Context(), `SELECT COALESCE(device_model_id::text, '-') || ' ' || COALESCE(device_memory::bigint::text, '-')
		FROM kernels WHERE id = $1`, d.kernel).Scan(&got)
	if err != nil {
		d.e.T.Fatal(err)
	}
	return got
}

// versions changes when a row of the kernel or of its devices is written or locked.
func (d *devices) versions() string {
	d.e.T.Helper()
	var got string
	err := d.e.Pool.QueryRow(d.e.T.Context(), `SELECT k.xmin::text || ' ' || k.xmax::text || ' ' ||
		COALESCE((SELECT string_agg(kd.ctid::text || ':' || kd.xmin::text || ':' || kd.xmax::text, ',' ORDER BY kd.id) FROM kernel_devices kd WHERE kd.kernel_id = k.id), '')
		FROM kernels k WHERE k.id = $1`, d.kernel).Scan(&got)
	if err != nil {
		d.e.T.Fatal(err)
	}
	return got
}

// A running kernel is filled by its next observation, and the one after writes nothing.
func TestTheDevicesOfARunningKernelAreRecordedOnce(t *testing.T) {
	d := newDevices(t)
	g0, g1 := d.add(agentA(), "gpu-0", "H100", deviceMemory), d.add(agentA(), "gpu-1", "H100", deviceMemory)
	d.observe(agentA(), allocated(nil, "gpu-0", "gpu-1"))
	if got := d.recorded(); !slices.Equal(got, devicesWith(deviceMemory, g0, g1)) {
		t.Fatalf("devices = %v, want the two with their memory", got)
	}
	if got := d.filled(); got != d.model("H100") {
		t.Fatalf("kernel = %s, want %s", got, d.model("H100"))
	}
	before := d.versions()
	d.observe(agentA(), allocated(nil, "gpu-0", "gpu-1"))
	if after := d.versions(); after != before {
		t.Errorf("versions = %s, want %s: the second observation wrote", after, before)
	}
}

func TestAMemoryShareRecordsTheMemoryItGot(t *testing.T) {
	d := newDevices(t)
	g0 := d.add(agentA(), "gpu-0", "H100", deviceMemory)
	share := int64(4) << 30
	d.observe(agentA(), allocated(&share, "gpu-0"))
	if got := d.recorded(); !slices.Equal(got, devicesWith(share, g0)) {
		t.Fatalf("devices = %v, want the share", got)
	}
	if got := d.filled(); got != d.model("H100") {
		t.Errorf("kernel = %s, want the memory of the device %s", got, d.model("H100"))
	}
}

func TestNothingIsRecordedWhileADeviceIsMissing(t *testing.T) {
	d := newDevices(t)
	g0 := d.add(agentA(), "gpu-0", "H100", deviceMemory)
	d.observe(agentA(), allocated(nil, "gpu-0", "gpu-1"))
	if got := d.recorded(); len(got) != 0 || d.filled() != "- -" {
		t.Fatalf("devices = %v, kernel = %s, want nothing", got, d.filled())
	}
	g1 := d.add(agentA(), "gpu-1", "H100", deviceMemory)
	d.observe(agentA(), allocated(nil, "gpu-0", "gpu-1"))
	if got := d.recorded(); !slices.Equal(got, devicesWith(deviceMemory, g0, g1)) {
		t.Errorf("devices = %v, want both", got)
	}
}

// Devices of several models or memories are recorded and the kernel stays empty; devices with no
// model give the memory only.
func TestTheKernelIsFilledOnlyByDevicesOfOneKind(t *testing.T) {
	for name, tc := range map[string]struct {
		models   [2]string
		memories [2]int64
		filled   string
	}{
		"two models":     {[2]string{"H100", "A100"}, [2]int64{deviceMemory, deviceMemory}, "- -"},
		"two memories":   {[2]string{"", ""}, [2]int64{deviceMemory, deviceMemory / 2}, "- -"},
		"one has a name": {[2]string{"H100", ""}, [2]int64{deviceMemory, deviceMemory}, "- -"},
		"no model":       {[2]string{"", ""}, [2]int64{deviceMemory, deviceMemory}, fmt.Sprintf("- %d", deviceMemory)},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDevices(t)
			d.add(agentA(), "gpu-0", tc.models[0], tc.memories[0])
			d.add(agentA(), "gpu-1", tc.models[1], tc.memories[1])
			d.observe(agentA(), allocated(nil, "gpu-0", "gpu-1"))
			if got := d.recorded(); len(got) != 2 {
				t.Fatalf("devices = %v, want two", got)
			}
			if got := d.filled(); got != tc.filled {
				t.Errorf("kernel = %s, want %s", got, tc.filled)
			}
		})
	}
}

// The record stays with the device the kernel got when another takes its location, and when a
// report does not know the allocation.
func TestARecordStaysWhenTheDeviceIsReplaced(t *testing.T) {
	d := newDevices(t)
	old := d.add(agentA(), "gpu-0", "H100", deviceMemory)
	d.observe(agentA(), allocated(nil, "gpu-0"))
	if _, err := d.e.Pool.Exec(t.Context(), `UPDATE agent_devices SET gone_at = now() WHERE id = $1`, old); err != nil {
		t.Fatal(err)
	}
	d.add(agentA(), "gpu-0", "H100", deviceMemory)
	for _, a := range []*session.KernelAllocation{allocated(nil, "gpu-0"), nil} {
		d.observe(agentA(), a)
		if got := d.recorded(); !slices.Equal(got, devicesWith(deviceMemory, old)) {
			t.Errorf("devices = %v, want the replaced one", got)
		}
	}
}

func TestARecordFollowsTheAgentTheKernelIsObservedOn(t *testing.T) {
	d := newDevices(t)
	d.add(agentA(), "gpu-0", "H100", deviceMemory)
	d.observe(agentA(), allocated(nil, "gpu-0"))
	other := agentID(2)
	d.e.AddAgent(other, d.e.GroupA, 16)
	moved := d.add(other, "gpu-0", "H100", deviceMemory)
	d.observe(other, allocated(nil, "gpu-0"))
	if got := d.recorded(); !slices.Equal(got, devicesWith(deviceMemory, moved)) {
		t.Errorf("devices = %v, want the device of the other agent", got)
	}
}

func TestARecordOnAnotherAgentRefillsTheKernel(t *testing.T) {
	const half = deviceMemory / 2
	for name, tc := range map[string]struct {
		models []string
		ended  bool
		want   func(d *devices) string
	}{
		"another model": {models: []string{"A100"}, want: func(d *devices) string {
			return fmt.Sprintf("%s %d", d.models[fmt.Sprintf("A100/%d", half)], half)
		}},
		"two models":   {models: []string{"A100", "L40"}, want: func(*devices) string { return "- -" }},
		"ended kernel": {models: []string{"A100"}, ended: true, want: func(d *devices) string { return d.model("H100") }},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDevices(t)
			d.add(agentA(), "gpu-0", "H100", deviceMemory)
			d.observe(agentA(), allocated(nil, "gpu-0"))
			other := agentID(2)
			d.e.AddAgent(other, d.e.GroupA, 16)
			var names []string
			for i, model := range tc.models {
				names = append(names, fmt.Sprintf("gpu-%d", i))
				d.add(other, names[i], model, half)
			}
			if tc.ended {
				if _, err := d.e.Pool.Exec(t.Context(), `UPDATE kernels SET state = 'terminated', terminated_at = now() WHERE id = $1`, d.kernel); err != nil {
					t.Fatal(err)
				}
			}
			d.observe(other, allocated(nil, names...))
			if got := d.recorded(); len(got) != len(names) {
				t.Fatalf("devices = %v, want the ones of the other agent", got)
			}
			if got, want := d.filled(), tc.want(d); got != want {
				t.Errorf("kernel = %s, want %s", got, want)
			}
		})
	}
}
