package agentstore_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	agentstore "github.com/lablup/backend.ai/internal/store/api/agent"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// deviceRow is a row of agent_devices a test inserts.
type deviceRow struct {
	name       string
	model      *string
	deviceUUID *string
	gone       bool
}

// device inserts a row of agent_devices and returns its id.
func (e *env) device(t *testing.T, id entity.AgentID, row deviceRow) uuid.UUID {
	t.Helper()
	var out uuid.UUID
	err := e.pool.QueryRow(t.Context(),
		`INSERT INTO agent_devices (agent_id, device_model_id, device_uuid, driver, pool, device_name, memory, shareable, attributes, gone_at)
		VALUES ($1, $2::uuid, $3, 'gpu.nvidia.com', 'node-1', $4, 1024, true, '{"productName":"H100"}', CASE WHEN $5 THEN now() END)
		RETURNING id`, id, row.model, row.deviceUUID, row.name, row.gone).Scan(&out)
	if err != nil {
		t.Fatalf("device %s: %v", row.name, err)
	}
	return out
}

func TestSearchDevicesOfAnAgent(t *testing.T) {
	e := newEnv(t)
	for _, name := range []string{"agent-1", "agent-2"} {
		if _, err := e.reporter.Report(t.Context(), report(name, epoch())); err != nil {
			t.Fatal(err)
		}
	}
	a, other := e.agentByName(t, "agent-1"), e.agentByName(t, "agent-2")
	var model string
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO device_models (display_name, memory) VALUES ('H100', 1024) RETURNING id::text`).Scan(&model); err != nil {
		t.Fatal(err)
	}
	gpu := "GPU-1"
	kept := e.device(t, a.ID, deviceRow{name: "gpu-0", model: &model, deviceUUID: &gpu})
	gone := e.device(t, a.ID, deviceRow{name: "gpu-1", gone: true})
	e.device(t, other.ID, deviceRow{name: "gpu-0"})

	res, err := e.store.SearchDevices(e.admin, a.ID, agent.NodeDeviceSearchInput{})
	if err != nil || res.Total != 2 || len(res.Items) != 2 {
		t.Fatalf("SearchDevices = %+v, %v", res, err)
	}
	// Newest first.
	if res.Items[0].ID.UUID() != gone || res.Items[1].ID.UUID() != kept {
		t.Fatalf("order = %v, %v", res.Items[0].ID, res.Items[1].ID)
	}
	if d := res.Items[0]; d.GoneAt == nil || d.DeviceUUID != nil || d.DeviceModelID != nil {
		t.Errorf("gone device = %+v", d)
	}
	d := res.Items[1]
	if d.AgentID != a.ID || d.DeviceModelID == nil || d.DeviceModelID.UUID().String() != model || d.DeviceUUID == nil || *d.DeviceUUID != gpu ||
		d.Driver != "gpu.nvidia.com" || d.Pool != "node-1" || d.DeviceName != "gpu-0" || d.Memory != "1024" || !d.Shareable ||
		string(d.Attributes) != `{"productName": "H100"}` || d.GoneAt != nil {
		t.Errorf("device = %+v", d)
	}

	yes, no := true, false
	modelID := d.DeviceModelID.UUID()
	for name, tc := range map[string]struct {
		filter agent.NodeDeviceFilter
		want   uuid.UUID
	}{
		"gone":         {agent.NodeDeviceFilter{Gone: &yes}, gone},
		"not gone":     {agent.NodeDeviceFilter{Gone: &no}, kept},
		"device uuid":  {agent.NodeDeviceFilter{DeviceUUID: &query.StringFilter{Equals: &gpu}}, kept},
		"device model": {agent.NodeDeviceFilter{DeviceModelID: &query.UUIDFilter{Equals: &modelID}}, kept},
		"field id":     {agent.NodeDeviceFilter{FieldID: &query.UUIDFilter{Equals: &gone}}, gone},
	} {
		got, err := e.store.SearchDevices(e.admin, a.ID, agent.NodeDeviceSearchInput{Filter: tc.filter})
		if err != nil || got.Total != 1 || got.Items[0].ID.UUID() != tc.want {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}

	if _, err := e.store.SearchDevices(e.user, a.ID, agent.NodeDeviceSearchInput{}); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("without READ of the agent: %v", err)
	}

	ids := []agent.NodeDeviceID{entity.NewFieldID[agent.NodeDeviceKind](kept), entity.NewFieldID[agent.NodeDeviceKind](gone)}
	bulk, err := e.store.BulkGetDevices(e.admin, ids)
	if err != nil || len(bulk.Successes) != 2 || bulk.Successes[0].ID != ids[0] || bulk.Successes[0].DeviceName != "gpu-0" {
		t.Errorf("BulkGetDevices = %+v, %v", bulk, err)
	}
	bulk, err = e.store.BulkGetDevices(e.user, ids)
	if err != nil || len(bulk.Successes) != 0 || len(bulk.Failed) != 2 {
		t.Errorf("BulkGetDevices without READ of the agent = %+v, %v", bulk, err)
	}
}

// The devices have no order field, so searchtest.CheckOrderIndexes does not reach the default order.
func TestDeviceOrderIndex(t *testing.T) {
	pool := dbtest.ReadOnly(t)
	spec := agentstore.DeviceSpecOf(buildStore(t, pool, rbacstore.Singletons{}))
	stmt, err := spec.Statement(search.Query{Columns: []schema.AnyCol{spec.IDColumn()}})
	if err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if _, err := tx.Exec(t.Context(), "SET LOCAL enable_seqscan = off"); err != nil {
		t.Fatal(err)
	}
	var plan string
	if err := tx.QueryRow(t.Context(), "EXPLAIN (FORMAT JSON) "+stmt.SQL, stmt.Args...).Scan(&plan); err != nil {
		t.Fatalf("explain: %v\n%s", err, stmt.SQL)
	}
	if !strings.Contains(plan, "ix_agent_devices_created_at") {
		t.Errorf("the default order does not use ix_agent_devices_created_at:\n%s\n%s", stmt.SQL, plan)
	}
}
