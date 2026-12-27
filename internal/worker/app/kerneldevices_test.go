package app_test

import (
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
	workeragent "github.com/lablup/backend.ai/internal/store/worker/agent"
	workersession "github.com/lablup/backend.ai/internal/store/worker/session"
	"github.com/lablup/backend.ai/internal/store/worker/session/sessiontest"
)

// The observation of a kernel finds the devices a node report recorded by their location.
func TestAKernelGetsTheDevicesTheNodeReportRecorded(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	agents, err := workeragent.New(e.Pool)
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
	sessions, err := workersession.New(e.Pool, wake, secrets)
	if err != nil {
		t.Fatal(err)
	}
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())

	// The fixture makes no graph node, which the registration of an agent needs.
	var groupName string
	if err := e.Pool.QueryRow(ctx, `WITH n AS (INSERT INTO virtual_entities (entity_type, entity_id) VALUES ('resource_group', $1))
		SELECT name FROM resource_groups WHERE id = $1`, e.GroupA).Scan(&groupName); err != nil {
		t.Fatal(err)
	}
	if _, err := agents.Report(ctx, agent.Report{
		Name: "cluster-a_node-a", ObservedAt: time.Now(), Status: agent.StatusAlive, ResourceGroup: groupName,
		Architecture: "x86_64", Version: "k8s",
		DeviceList: &agent.DeviceList{Devices: []agent.Device{
			{UUID: "GPU-a", Driver: "gpu.nvidia.com", Pool: "node-a", Name: "gpu-0", Model: "H100", Memory: "85899345920"},
		}},
	}); err != nil {
		t.Fatal(err)
	}
	var agentID, device uuid.UUID
	if err := e.Pool.QueryRow(ctx, `SELECT agent_id, id FROM agent_devices`).Scan(&agentID, &device); err != nil {
		t.Fatal(err)
	}
	_, kernel := e.AddSession(e.GroupA, "a")
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE kernels SET state = 'running', agent_id = @p2, started_at = now() WHERE id = @p1`, pgx.NamedArgs{"p1": kernel, "p2": agentID})
	})
	e.Observe(kernel, "running", "{}")

	on := entity.NewID[entity.AgentKind](agentID)
	if _, err := sessions.RecordObservations(ctx, []session.KernelReport{{
		Name: kernel.String(), State: session.ObservedRunning, AgentID: &on, At: time.Now(),
		Allocation: &session.KernelAllocation{Devices: []session.AllocatedDevice{{Driver: "gpu.nvidia.com", Pool: "node-a", Name: "gpu-0"}}},
	}}); err != nil {
		t.Fatal(err)
	}
	rows, err := e.Pool.Query(ctx, `SELECT agent_device_id FROM kernel_devices WHERE kernel_id = $1`, kernel)
	if err != nil {
		t.Fatal(err)
	}
	got, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil || !slices.Equal(got, []uuid.UUID{device}) {
		t.Errorf("kernel devices = %v, %v, want %s", got, err, device)
	}
}
