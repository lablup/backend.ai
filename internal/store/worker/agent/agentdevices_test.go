package workeragent_test

import (
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/agent"
)

const gib = int64(1) << 30

// gpu is a device of the pool `node-1` of the GPU driver.
func gpu(name, deviceUUID, model string, memory int64) agent.Device {
	d := agent.Device{
		UUID: deviceUUID, Driver: "gpu.nvidia.com", Pool: "node-1", Name: name, Model: model,
		Memory: fmt.Sprint(memory), Attributes: []byte(`{"uuid":{"string":"` + deviceUUID + `"}}`),
	}
	if model != "" {
		d.Generation = "Hopper"
	}
	return d
}

func devices(d ...agent.Device) *agent.DeviceList { return &agent.DeviceList{Devices: d} }

func (f *environmentFixture) strings(t *testing.T, sql string, args ...any) []string {
	t.Helper()
	rows, err := f.pool.Query(t.Context(), sql, args...)
	if err != nil {
		t.Fatal(err)
	}
	got, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// stored returns "<device> <uuid> <model> <GiB> <present>" of the devices of the agents, sorted.
func (f *environmentFixture) stored(t *testing.T) []string {
	t.Helper()
	got := f.strings(t, `SELECT concat_ws(' ', d.device_name, coalesce(d.device_uuid, '-'), coalesce(m.display_name, '-'),
			(d.memory / 1073741824)::bigint, (d.gone_at IS NULL)::text)
		FROM agent_devices d LEFT JOIN device_models m ON m.id = d.device_model_id`)
	slices.Sort(got)
	return got
}

// versions changes when a device row is written.
func (f *environmentFixture) versions(t *testing.T) []string {
	t.Helper()
	return f.strings(t, `SELECT concat_ws(' ', id, xmin, updated_at, gone_at) FROM agent_devices ORDER BY id`)
}

func (f *environmentFixture) send(t *testing.T, l heldLease, at time.Time, list *agent.DeviceList) {
	t.Helper()
	r := f.report(at)
	r.DeviceList = list
	if _, err := f.agents.ReportFromEnvironment(t.Context(), f.write(l), r); err != nil {
		t.Fatal(err)
	}
}

func want(t *testing.T, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestAReportRecordsTheDevicesAndMakesTheirModels(t *testing.T) {
	f := newEnvironment(t)
	l, _ := f.acquire(t, "worker-1")
	now := time.Now()
	all := devices(gpu("gpu-0", "a", "H100", 80*gib), gpu("gpu-1", "b", "H100", 80*gib),
		gpu("mig-0", "m", "H100", 10*gib), gpu("gpu-2", "", "", 40*gib))
	f.send(t, l, now, all)

	want(t, f.stored(t), "gpu-0 a H100 80 true", "gpu-1 b H100 80 true", "gpu-2 - - 40 true", "mig-0 m H100 10 true")
	models := `SELECT concat_ws(' ', m.display_name, m.generation, (m.memory / 1073741824)::bigint, coalesce(m.vendor, '-'), n.driver,
			(SELECT count(*) FROM virtual_entities e
				JOIN entity_memberships em ON em.member_entity_id = e.id AND NOT em.capped
				JOIN scope_bindings b ON b.virtual_entity_id = e.id AND b.scope_entity_id = em.virtual_entity_id
				JOIN virtual_entities s ON s.id = em.virtual_entity_id
				JOIN global_entities g ON g.id = s.entity_id AND g.name = 'public'
				WHERE e.entity_type = 'device_model' AND e.entity_id = m.id))
		FROM device_models m LEFT JOIN device_model_names n ON n.device_model_id = m.id ORDER BY m.memory`
	want(t, f.strings(t, models), "H100 Hopper 10 - gpu.nvidia.com 1", "H100 Hopper 80 - gpu.nvidia.com 1")

	before := f.versions(t)
	f.send(t, l, now.Add(time.Minute), all)
	want(t, f.versions(t), before...)

	// An older report, a report without a device list and one of an unknown pool change nothing.
	f.send(t, l, now.Add(-time.Minute), devices())
	f.send(t, l, now.Add(2*time.Minute), nil)
	f.send(t, l, now.Add(3*time.Minute), &agent.DeviceList{UnknownPools: []agent.DevicePool{{Driver: "gpu.nvidia.com", Name: "node-1"}}})
	want(t, f.versions(t), before...)

	// An administrator renames a model; a report keeps the name.
	if _, err := f.pool.Exec(t.Context(), `UPDATE device_models SET display_name = 'H100 80', generation = NULL WHERE memory = $1`, 80*gib); err != nil {
		t.Fatal(err)
	}
	f.send(t, l, now.Add(4*time.Minute), all)
	want(t, f.strings(t, models), "H100 Hopper 10 - gpu.nvidia.com 1", "H100 80 80 - gpu.nvidia.com 1")
}

func TestAReplacedDeviceIsGoneAndAReturningOneUsesItsRow(t *testing.T) {
	f := newEnvironment(t)
	l, _ := f.acquire(t, "worker-1")
	now := time.Now()
	f.send(t, l, now, devices(gpu("gpu-0", "a", "H100", 80*gib), gpu("gpu-1", "", "", 40*gib)))
	id := f.strings(t, `SELECT id::text FROM agent_devices WHERE device_uuid = 'a'`)

	f.send(t, l, now.Add(time.Minute), devices(gpu("gpu-0", "c", "H100", 80*gib)))
	want(t, f.stored(t), "gpu-0 a H100 80 false", "gpu-0 c H100 80 true", "gpu-1 - - 40 false")

	// A device that is gone already keeps the time it went.
	gone := `SELECT concat_ws(' ', device_name, xmin, gone_at) FROM agent_devices WHERE device_name = 'gpu-1'`
	before := f.strings(t, gone)
	f.send(t, l, now.Add(2*time.Minute), devices(gpu("gpu-0", "a", "H100", 80*gib)))
	want(t, f.strings(t, gone), before...)
	want(t, f.stored(t), "gpu-0 a H100 80 true", "gpu-0 c H100 80 false", "gpu-1 - - 40 false")
	want(t, f.strings(t, `SELECT id::text FROM agent_devices WHERE device_uuid = 'a'`), id...)

	// A UUID listed twice identifies the first device; the other is found by its location.
	f.send(t, l, now.Add(3*time.Minute), devices(gpu("gpu-0", "a", "H100", 80*gib), gpu("gpu-1", "a", "", 40*gib)))
	want(t, f.stored(t), "gpu-0 a H100 80 true", "gpu-0 c H100 80 false", "gpu-1 - - 40 true")
}

func TestReportsThatSeeAModelAtTheSameTimeMakeOne(t *testing.T) {
	f := newEnvironment(t)
	l, _ := f.acquire(t, "worker-1")
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			r := f.report(time.Now())
			r.Name = fmt.Sprintf("cluster-a_node-%d", i)
			r.DeviceList = devices(gpu("gpu-0", uuid.NewSHA1(uuid.Nil, []byte(r.Name)).String(), "H100", 80*gib),
				gpu("gpu-1", "", "A100", 40*gib))
			if _, err := f.agents.ReportFromEnvironment(t.Context(), f.write(l), r); err != nil {
				t.Error(err)
			}
		}()
	}
	close(start)
	wg.Wait()
	want(t, f.strings(t, `SELECT concat_ws(' ', (SELECT count(*) FROM device_models), (SELECT count(*) FROM device_model_names),
		(SELECT count(*) FROM agent_devices WHERE device_model_id IS NOT NULL))`), "2 2 12")
}

func TestPurgeDeletesTheLongGoneDevicesNoKernelRecordRefersTo(t *testing.T) {
	f := newEnvironment(t)
	l, _ := f.acquire(t, "worker-1")
	f.send(t, l, time.Now(), devices(gpu("old", "a", "", gib), gpu("used", "b", "", gib), gpu("recent", "c", "", gib), gpu("here", "d", "", gib)))
	if err := pgx.BeginFunc(t.Context(), f.pool, func(tx pgx.Tx) error {
		for _, sql := range []string{
			// The kernel of the record is not made.
			`SET LOCAL session_replication_role = replica`,
			`UPDATE agent_devices SET gone_at = now() - interval '8 days' WHERE device_name IN ('old', 'used')`,
			`UPDATE agent_devices SET gone_at = now() - interval '6 days' WHERE device_name = 'recent'`,
			`INSERT INTO kernel_devices (kernel_id, agent_device_id, memory) SELECT uuid_generate_v7(), id, memory FROM agent_devices WHERE device_name = 'used'`,
		} {
			if _, err := tx.Exec(t.Context(), sql); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	n, err := f.agents.PurgeGoneDevices(t.Context(), 7*24*time.Hour, 10)
	if err != nil || n != 1 {
		t.Fatalf("PurgeGoneDevices = %d, %v, want 1", n, err)
	}
	want(t, f.strings(t, `SELECT device_name FROM agent_devices ORDER BY device_name`), "here", "recent", "used")
}
