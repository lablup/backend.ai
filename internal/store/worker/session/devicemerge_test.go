package workersession_test

import (
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// A merge of the device model of the new GPU commits while the observation waits to lock it. The
// node report fills the kernel it leaves empty (store/worker/agent).
func TestAMergeThatCommitsBeforeTheFillLeavesTheKernelToTheNodeReport(t *testing.T) {
	d := newDevices(t)
	d.add(agentA(), "gpu-0", "H100", deviceMemory)
	d.observe(agentA(), allocated(nil, "gpu-0"))
	other := agentID(2)
	d.e.AddAgent(other, d.e.GroupA, 16)
	moved := d.add(other, "gpu-0", "A100", deviceMemory)
	source := d.models["A100/85899345920"]
	target := uuid.Must(uuid.NewV7())

	merge, err := d.e.Pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = merge.Rollback(t.Context()) }()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := merge.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO device_models (id, display_name, memory) VALUES ($1, 'B200', $2)`, target, deviceMemory)
	exec(`SELECT id FROM device_models WHERE id = $1 FOR UPDATE`, source)

	observed := make(chan error, 1)
	id := entity.NewID[entity.AgentKind](other)
	report := []session.KernelReport{{
		Name: d.kernel.String(), State: session.ObservedRunning, AgentID: &id, At: d.at.Add(time.Second),
		Allocation: allocated(nil, "gpu-0"),
	}}
	ctx := workerCtx(t)
	go func() {
		_, err := d.s.RecordObservations(ctx, report)
		observed <- err
	}()
	for waiting := 0; waiting == 0; time.Sleep(10 * time.Millisecond) {
		select {
		case err := <-observed:
			t.Fatalf("the observation did not wait for the merge: %v", err)
		default:
		}
		if err := d.e.Pool.QueryRow(t.Context(), `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock' AND query LIKE '%LockKernelDeviceModels%'`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO device_model_names (driver, model_name, memory, device_model_id) VALUES ('gpu.nvidia.com', 'A100', $1, $2)`, deviceMemory, target)
	exec(`UPDATE agent_devices SET device_model_id = $2 WHERE device_model_id = $1`, source, target)
	exec(`UPDATE kernels SET device_model_id = $2 WHERE device_model_id = $1`, source, target)
	exec(`DELETE FROM device_models WHERE id = $1`, source)
	if err := merge.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-observed; err != nil {
		t.Fatal(err)
	}
	if got := d.filled(); got != "- -" {
		t.Errorf("kernel = %s, want nothing of the earlier GPU or of a model it did not lock", got)
	}
	if got := d.recorded(); !slices.Equal(got, devicesWith(deviceMemory, moved)) {
		t.Errorf("devices = %v, want the one of the other agent", got)
	}
}
