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

// capacityOf reads the capacity of a slot of the only agent, found false for a slot with no row.
func (f *environmentFixture) capacityOf(t *testing.T, slot string) (capacity string, found bool) {
	t.Helper()
	rows, err := f.pool.Query(t.Context(), `SELECT r.capacity::text
		FROM agent_resources r JOIN resource_slot_types t ON t.id = r.resource_slot_type_id WHERE t.slot_name = $1`, slot)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if !rows.Next() {
		return "", false
	}
	if err := rows.Scan(&capacity); err != nil {
		t.Fatal(err)
	}
	return capacity, true
}

func TestAReportStoresTheCapacityOfTheGPUSlot(t *testing.T) {
	f := newEnvironment(t)
	f.slotTypes(t)
	l, _ := f.acquire(t, "worker-1")
	r := f.report(time.Now())
	r.Capacities = []agent.Capacity{{SlotName: "cpu", Capacity: "8"}, {SlotName: "cuda.mem", Capacity: "171798691840"}}
	if _, err := f.agents.ReportFromEnvironment(t.Context(), f.write(l), r); err != nil {
		t.Fatal(err)
	}
	if got, found := f.capacityOf(t, "cuda.mem"); !found || got != "171798691840.000000" {
		t.Errorf("cuda.mem = %s, %v, want the capacity of the report", got, found)
	}
}

func TestAReportWithoutTheGPUSlotDropsTheVacantRow(t *testing.T) {
	f := newEnvironment(t)
	f.slotTypes(t)
	l, _ := f.acquire(t, "worker-1")
	now := time.Now()
	r := f.report(now)
	r.Capacities = []agent.Capacity{{SlotName: "cpu", Capacity: "8"}, {SlotName: "cuda.mem", Capacity: "1073741824"}}
	if _, err := f.agents.ReportFromEnvironment(t.Context(), f.write(l), r); err != nil {
		t.Fatal(err)
	}
	// The node lost its devices: it reports no GPU slot, and the row nothing holds goes.
	r = f.report(now.Add(time.Minute))
	r.Capacities = []agent.Capacity{{SlotName: "cpu", Capacity: "8"}}
	if _, err := f.agents.ReportFromEnvironment(t.Context(), f.write(l), r); err != nil {
		t.Fatalf("a report without the GPU slot = %v, want it stored", err)
	}
	if _, found := f.capacityOf(t, "cuda.mem"); found {
		t.Error("the vacant cuda.mem row stayed")
	}
}
