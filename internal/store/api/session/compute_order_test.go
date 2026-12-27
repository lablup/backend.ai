package sessionstore_test

import (
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// agentWithID is an alive agent of the group under the id, with one device of the model.
func (e *env) agentWithID(t *testing.T, id uuid.UUID, model devicemodelentity.DeviceModelID) {
	t.Helper()
	args := pgx.NamedArgs{"p1": id, "p2": e.Group, "p3": e.CPU, "p4": e.CudaMem, "p5": model.UUID(), "p6": int64(80) << 30}
	e.Exec(t, `INSERT INTO agents (id, name, resource_group_id, version, architecture) VALUES (@p1, 'agent-'||@p1::uuid::text, @p2, '1', 'x86_64')`, args)
	e.Exec(t, `INSERT INTO runtime_objects (external_kind, external_id, target_type, target_id, observed_state, observed_at, observed)
		VALUES ('node', 'agent-'||@p1::uuid::text, 'agent', @p1::uuid, 'alive', now(), '{}')`, args)
	e.Exec(t, `INSERT INTO agent_resources (agent_id, resource_slot_type_id, capacity) VALUES (@p1, @p3, 64), (@p1, @p4, @p6)`, args)
	e.Exec(t, `INSERT INTO agent_devices (agent_id, device_model_id, driver, pool, device_name, memory, shareable)
		VALUES (@p1, @p5, 'gpu.nvidia.com', 'p', @p1::uuid::text, @p6, true)`, args)
}

// The computation takes the agents in the order of the placement, whatever order they are read in.
func TestComputeScheduleTakesTheAgentThePlacementTakes(t *testing.T) {
	e := newEnv(t)
	h100, a100 := e.newModel(t, "H100", 80), e.newModel(t, "A100", 80)
	// The higher id goes in first.
	high := uuid.MustParse("ffffffff-0000-7000-8000-000000000000")
	low := uuid.MustParse("00000000-0000-7000-8000-000000000001")
	e.agentWithID(t, high, h100)
	e.agentWithID(t, low, a100)

	in := e.computeGPU(session.SingleNode, []session.SlotInput{devicesOf("1")})
	fits, err := e.store.ComputeSchedule(e.admin, in)
	if err != nil {
		t.Fatal(err)
	}
	agents, models := e.createAndPlace(t, "ordered", in)
	if !slices.Equal(agents, []uuid.UUID{low}) || fits[0].DeviceModelID == nil || *fits[0].DeviceModelID != *models[0] || *models[0] != a100 {
		t.Errorf("computed %v, placed %v on %v, want the A100 of the lower id", fits[0].DeviceModelID, models, agents)
	}
}
