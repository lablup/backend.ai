package workeragent_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/agent"
)

// got makes a kernel of the state that has a record of each device, with the device memory the
// record of devices with no model name fills.
func (f *environmentFixture) got(t *testing.T, state string, deviceNames ...string) uuid.UUID {
	t.Helper()
	kernel := uuid.Must(uuid.NewV7())
	err := pgx.BeginFunc(t.Context(), f.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		if _, err := tx.Exec(t.Context(), `INSERT INTO kernels (id, session_id, kernel_group_id, agent_id, cluster_idx, local_rank, cluster_hostname, state, device_memory, terminated_at, state_changed_at, updated_at)
			SELECT $1, gen_random_uuid(), gen_random_uuid(), id, 1, 0, 'main1', $2::text, $3, CASE WHEN $2::text = 'terminated' THEN now() END, now(), now() FROM agents WHERE name = $4`,
			kernel, state, 80*gib, f.report(time.Now()).Name); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), `INSERT INTO kernel_devices (kernel_id, agent_device_id, memory)
			SELECT $1, id, memory FROM agent_devices WHERE device_name = ANY($2)`, kernel, deviceNames)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return kernel
}

// kernelModel returns the name of the device model of the kernel, "-" for an empty one.
func (f *environmentFixture) kernelModel(t *testing.T, kernel uuid.UUID) string {
	t.Helper()
	got := f.strings(t, `SELECT coalesce(m.display_name, '-') FROM kernels k LEFT JOIN device_models m ON m.id = k.device_model_id WHERE k.id = $1`, kernel)
	return got[0]
}

func TestADeviceModelThatADeviceGetsLaterFillsTheKernelsThatGotIt(t *testing.T) {
	f := newEnvironment(t)
	l, _ := f.acquire(t, "worker-1")
	now := time.Now()
	unnamed := []agent.Device{gpu("gpu-0", "a", "", 80*gib), gpu("gpu-1", "b", "", 80*gib), gpu("gpu-2", "c", "", 80*gib)}
	f.send(t, l, now, devices(unnamed...))
	running := f.got(t, "running", "gpu-0")
	mixed := f.got(t, "running", "gpu-1", "gpu-2")
	ended := f.got(t, "terminated", "gpu-0")

	named := []agent.Device{gpu("gpu-0", "a", "H100", 80*gib), gpu("gpu-1", "b", "H100", 80*gib), gpu("gpu-2", "c", "A100", 80*gib)}
	f.send(t, l, now.Add(time.Minute), devices(named...))
	want(t, []string{f.kernelModel(t, running), f.kernelModel(t, mixed), f.kernelModel(t, ended)}, "H100", "-", "-")

	// A report with no kernel to fill writes no kernel.
	versions := `SELECT concat_ws(' ', id, xmin) FROM kernels ORDER BY id`
	before := f.strings(t, versions)
	f.send(t, l, now.Add(2*time.Minute), devices(named...))
	named[0].Shareable = true
	f.send(t, l, now.Add(3*time.Minute), devices(named...))
	want(t, f.strings(t, versions), before...)
}

// The observation of a kernel commits after the report that named its device, so neither saw the
// other.
func TestAKernelRecordedWhileAReportNamesItsDeviceIsFilledByTheNextReport(t *testing.T) {
	f := newEnvironment(t)
	l, _ := f.acquire(t, "worker-1")
	now := time.Now()
	f.send(t, l, now, devices(gpu("gpu-0", "a", "", 80*gib)))
	kernel := f.got(t, "running")
	observation, err := f.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = observation.Rollback(t.Context()) }()
	if _, err := observation.Exec(t.Context(), `INSERT INTO kernel_devices (kernel_id, agent_device_id, memory)
		SELECT $1, id, memory FROM agent_devices`, kernel); err != nil {
		t.Fatal(err)
	}
	f.send(t, l, now.Add(time.Minute), devices(gpu("gpu-0", "a", "H100", 80*gib)))
	if err := observation.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	f.send(t, l, now.Add(2*time.Minute), devices(gpu("gpu-0", "a", "H100", 80*gib)))
	want(t, []string{f.kernelModel(t, kernel)}, "H100")
}

// A running kernel observed on another agent keeps the agent id of the earlier one.
func TestAKernelThatHoldsTheIDOfAnotherAgentIsFilled(t *testing.T) {
	f := newEnvironment(t)
	l, _ := f.acquire(t, "worker-1")
	now := time.Now()
	f.send(t, l, now, devices(gpu("gpu-0", "a", "", 80*gib)))
	kernel := f.got(t, "running", "gpu-0")
	err := pgx.BeginFunc(t.Context(), f.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), `UPDATE kernels SET agent_id = gen_random_uuid() WHERE id = $1`, kernel)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	f.send(t, l, now.Add(time.Minute), devices(gpu("gpu-0", "a", "H100", 80*gib)))
	want(t, []string{f.kernelModel(t, kernel)}, "H100")
}

// An observation that replaces the records of a kernel holds its key, and the fill does not read
// the records it has not committed.
func TestAKernelAnObservationHoldsIsLeftToTheNextReport(t *testing.T) {
	f := newEnvironment(t)
	l, _ := f.acquire(t, "worker-1")
	now := time.Now()
	f.send(t, l, now, devices(gpu("gpu-0", "a", "", 80*gib)))
	kernel := f.got(t, "running", "gpu-0")
	observation, err := f.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = observation.Rollback(t.Context()) }()
	if _, err := observation.Exec(t.Context(), `SELECT 1 FROM kernels WHERE id = $1 FOR KEY SHARE`, kernel); err != nil {
		t.Fatal(err)
	}
	f.send(t, l, now.Add(time.Minute), devices(gpu("gpu-0", "a", "H100", 80*gib)))
	want(t, []string{f.kernelModel(t, kernel)}, "-")
	if err := observation.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	f.send(t, l, now.Add(2*time.Minute), devices(gpu("gpu-0", "a", "H100", 80*gib)))
	want(t, []string{f.kernelModel(t, kernel)}, "H100")
}

// An observation leaves both values empty when a merge commits before it fills the kernel.
func TestAKernelThatHasNeitherDeviceModelNorMemoryGetsBoth(t *testing.T) {
	f := newEnvironment(t)
	l, _ := f.acquire(t, "worker-1")
	now := time.Now()
	f.send(t, l, now, devices(gpu("gpu-0", "a", "H100", 80*gib)))
	kernel := f.got(t, "running", "gpu-0")
	if _, err := f.pool.Exec(t.Context(), `UPDATE kernels SET device_memory = NULL WHERE id = $1`, kernel); err != nil {
		t.Fatal(err)
	}
	f.send(t, l, now.Add(time.Minute), devices(gpu("gpu-0", "a", "H100", 80*gib)))
	want(t, []string{f.kernelModel(t, kernel)}, "H100")
	want(t, f.strings(t, `SELECT device_memory::bigint::text FROM kernels WHERE id = $1`, kernel), fmt.Sprint(80*gib))
}
