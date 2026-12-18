package workeragent_test

import (
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/domain/agent"
)

// slotTypes inserts the resource slot types the reports use.
func (f *environmentFixture) slotTypes(t *testing.T) {
	t.Helper()
	if _, err := f.pool.Exec(t.Context(), `INSERT INTO resource_slot_types (slot_name, slot_type) VALUES ('cpu', 'count'), ('cuda.mem', 'bytes') ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	}
}

// deviceRow is the capacity and the devices of a slot of the agent.
type deviceRow struct {
	capacity string
	count    *int32
	memory   *string
	shared   *int32
}

// readDeviceRow reads the capacity and the devices of a slot of the only agent, found false for a
// slot with no row.
func (f *environmentFixture) readDeviceRow(t *testing.T, slot string) (row deviceRow, found bool) {
	t.Helper()
	rows, err := f.pool.Query(t.Context(), `SELECT r.capacity::text, r.device_count, r.device_memory::text, r.device_shareable
		FROM agent_resources r JOIN resource_slot_types t ON t.id = r.resource_slot_type_id WHERE t.slot_name = $1`, slot)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if !rows.Next() {
		return deviceRow{}, false
	}
	if err := rows.Scan(&row.capacity, &row.count, &row.memory, &row.shared); err != nil {
		t.Fatal(err)
	}
	return row, true
}

func TestAReportStoresTheDevicesOfTheGPUSlot(t *testing.T) {
	f := newEnvironment(t)
	f.slotTypes(t)
	l, _ := f.acquire(t, "worker-1")
	r := f.report(time.Now())
	r.Capacities = []agent.Capacity{
		{SlotName: "cpu", Capacity: "8"},
		{SlotName: "cuda.mem", Capacity: "171798691840", Devices: &agent.Devices{Count: 3, Memory: "42949672960", Shareable: 2}},
	}
	if _, err := f.agents.ReportFromEnvironment(t.Context(), f.write(l), r); err != nil {
		t.Fatal(err)
	}
	row, found := f.readDeviceRow(t, "cuda.mem")
	if !found || row.capacity != "171798691840.000000" || row.count == nil || *row.count != 3 || row.memory == nil || *row.memory != "42949672960.000000" {
		t.Errorf("cuda.mem = %+v, %v, want the capacity with 3 devices of 40 GiB", row, found)
	}
	if row.shared == nil || *row.shared != 2 {
		t.Errorf("shareable devices = %v, want 2", row.shared)
	}
	if cpu, _ := f.readDeviceRow(t, "cpu"); cpu.count != nil {
		t.Error("cpu has devices")
	}
}

func TestAReportWithoutDevicesKeepsNoDevicesAndDropsTheVacantGPUSlot(t *testing.T) {
	f := newEnvironment(t)
	f.slotTypes(t)
	l, _ := f.acquire(t, "worker-1")
	now := time.Now()
	r := f.report(now)
	r.Capacities = []agent.Capacity{
		{SlotName: "cpu", Capacity: "8"},
		{SlotName: "cuda.mem", Capacity: "1073741824", Devices: &agent.Devices{Count: 1, Memory: "1073741824"}},
	}
	if _, err := f.agents.ReportFromEnvironment(t.Context(), f.write(l), r); err != nil {
		t.Fatal(err)
	}
	// The node lost its devices: it reports no GPU slot, and the row nothing holds goes.
	r = f.report(now.Add(time.Minute))
	r.Capacities = []agent.Capacity{{SlotName: "cpu", Capacity: "8"}}
	if _, err := f.agents.ReportFromEnvironment(t.Context(), f.write(l), r); err != nil {
		t.Fatalf("a report without the GPU slot = %v, want it stored", err)
	}
	if _, found := f.readDeviceRow(t, "cuda.mem"); found {
		t.Error("the vacant cuda.mem row stayed")
	}
}

func TestAReportOfDevicesWithoutACountOrMemoryIsInvalid(t *testing.T) {
	f := newEnvironment(t)
	for name, d := range map[string]*agent.Devices{
		"no count":     {Count: 0, Memory: "1"},
		"no memory":    {Count: 1, Memory: "0"},
		"not a number": {Count: 1, Memory: "lots"},
	} {
		r := f.report(time.Now())
		r.Capacities = []agent.Capacity{{SlotName: "cuda.mem", Capacity: "1", Devices: d}}
		if err := r.Validate(); err == nil {
			t.Errorf("%s: the report was valid", name)
		}
	}
}
