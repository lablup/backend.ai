package workeragent_test

import (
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
	now := time.Now()
	unnamed := []agent.Device{gpu("gpu-0", "a", "", 80*gib), gpu("gpu-1", "b", "", 80*gib), gpu("gpu-2", "c", "", 80*gib)}
	f.send(t, now, devices(unnamed...))
	running := f.got(t, "running", "gpu-0")
	mixed := f.got(t, "running", "gpu-1", "gpu-2")
	ended := f.got(t, "terminated", "gpu-0")

	named := []agent.Device{gpu("gpu-0", "a", "H100", 80*gib), gpu("gpu-1", "b", "H100", 80*gib), gpu("gpu-2", "c", "A100", 80*gib)}
	f.send(t, now.Add(time.Minute), devices(named...))
	want(t, []string{f.kernelModel(t, running), f.kernelModel(t, mixed), f.kernelModel(t, ended)}, "H100", "-", "-")

	// A report that changes no device model writes no kernel, not even an empty one it could fill.
	if _, err := f.pool.Exec(t.Context(), `UPDATE kernels SET device_model_id = NULL WHERE id = $1`, running); err != nil {
		t.Fatal(err)
	}
	versions := `SELECT concat_ws(' ', id, xmin, xmax) FROM kernels ORDER BY id`
	before := f.strings(t, versions)
	f.send(t, now.Add(2*time.Minute), devices(named...))
	named[0].Shareable = true
	f.send(t, now.Add(3*time.Minute), devices(named...))
	want(t, f.strings(t, versions), before...)
}
