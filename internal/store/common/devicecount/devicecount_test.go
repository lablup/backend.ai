package devicecount_test

import (
	"math/big"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/gpufit"
	"github.com/lablup/backend.ai/internal/store/common/devicecount"
)

// node counts an agent as an entity store does.
func node(a devicecount.Agent) gpufit.Node {
	devices := make([]gpufit.Device, len(a.Devices))
	for i, d := range a.Devices {
		devices[i] = gpufit.Device(d)
	}
	holds := make([]gpufit.Hold, len(a.Holds))
	for i, h := range a.Holds {
		holds[i] = gpufit.Hold(h)
	}
	return gpufit.NewNode(a.ID, devices, holds)
}

// Of 8 devices one is gone. The kernels: 3 whole devices with no record of the devices, a share
// that got a device, one that got the gone device, a freed one, and on the second agent one with
// no group and no devices.
func TestNodesCountsTheDevicesAndTheHolds(t *testing.T) {
	pool := dbtest.New(t)
	agent, old, empty := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	model, group := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	const memory = int64(80) << 30
	err := pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
		exec := func(sql string, args pgx.NamedArgs) {
			if _, err := tx.Exec(t.Context(), sql, args); err != nil {
				t.Fatalf("%s: %v", sql, err)
			}
		}
		// The fixture names only the rows the reads join.
		exec(`SET LOCAL session_replication_role = replica`, nil)
		exec(`INSERT INTO device_models (id, display_name, memory) VALUES (@id, 'H100', @memory)`, pgx.NamedArgs{"id": model, "memory": memory})
		devices := make([]uuid.UUID, 8)
		for i := range devices {
			devices[i] = uuid.Must(uuid.NewV7())
			exec(`INSERT INTO agent_devices (id, agent_id, device_model_id, driver, pool, device_name, memory, shareable, gone_at)
				VALUES (@id, @agent, @model, 'd', 'p', @name, @memory, true, CASE WHEN @gone::bool THEN now() END)`,
				pgx.NamedArgs{"id": devices[i], "agent": agent, "model": model, "memory": memory, "gone": i == 7, "name": devices[i].String()})
		}
		exec(`INSERT INTO agent_devices (agent_id, driver, pool, device_name, memory) VALUES (@agent, 'd', 'p', 'g0', @memory)`,
			pgx.NamedArgs{"agent": old, "memory": memory})
		exec(`INSERT INTO kernel_groups (id, session_id, role, replica_count, image_name, cuda_devices) VALUES (@id, @id, 'main', 1, 'img', 0)`,
			pgx.NamedArgs{"id": group})
		index := 0
		kernel := func(on uuid.UUID, whole int, amount int64, recorded, freed bool, received ...uuid.UUID) {
			id, kernelGroup := uuid.Must(uuid.NewV7()), group
			if whole > 0 {
				kernelGroup = uuid.Must(uuid.NewV7())
				exec(`INSERT INTO kernel_groups (id, session_id, role, replica_count, image_name, cuda_devices) VALUES (@id, @id, 'main', 1, 'img', @whole)`,
					pgx.NamedArgs{"id": kernelGroup, "whole": whole})
			}
			index++
			args := pgx.NamedArgs{"index": index, "id": id, "group": kernelGroup, "agent": on, "model": nil, "memory": nil, "amount": amount, "freed": freed}
			if recorded {
				args["model"], args["memory"] = model, memory
			}
			exec(`INSERT INTO kernels (id, session_id, kernel_group_id, cluster_idx, local_rank, cluster_hostname, state, state_changed_at, updated_at, agent_id, device_model_id, device_memory)
				VALUES (@id, @id, @group, @index, 0, 'main1', 'running', now(), now(), @agent, @model, @memory)`, args)
			exec(`INSERT INTO resource_allocations (kernel_id, requested, used, freed_at, resource_slot_type_id)
				SELECT @id, @amount, @amount, CASE WHEN @freed::bool THEN now() END, id FROM resource_slot_types WHERE slot_name = 'cuda.mem'`, args)
			for _, d := range received {
				exec(`INSERT INTO kernel_devices (kernel_id, agent_device_id, memory) VALUES (@id, @device, @memory)`,
					pgx.NamedArgs{"id": id, "device": d, "memory": amount})
			}
		}
		kernel(agent, 3, 3*memory, true, false)
		kernel(agent, 0, memory/2, true, false, devices[0])
		kernel(agent, 0, memory/2, true, false, devices[7])
		kernel(agent, 0, memory, true, true)
		kernel(old, 1, memory, false, false)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	ids := []entity.AgentID{entity.NewID[entity.AgentKind](old), entity.NewID[entity.AgentKind](agent), entity.NewID[entity.AgentKind](empty)}
	agents, err := dbtest.InTxValue(t, pool, func(tx pgx.Tx) ([]devicecount.Agent, error) {
		return devicecount.New().Agents(t.Context(), tx, ids)
	})
	if err != nil {
		t.Fatal(err)
	}
	nodes := make([]gpufit.Node, len(agents))
	for i, a := range agents {
		nodes[i] = node(a)
	}
	if len(nodes) != 3 || nodes[0].ID != ids[0] || nodes[1].ID != ids[1] || len(nodes[2].Groups) != 0 {
		t.Fatalf("nodes = %+v, want the three agents in the order of the ids", nodes)
	}
	if first := nodes[0]; !first.Unrecorded || len(first.Groups) != 1 || first.Groups[0].Model != nil || first.Groups[0].Total != 1 || first.Groups[0].Free() != 0 {
		t.Errorf("the old agent = %+v, want an unrecorded hold and 1 unnamed device, not free", first)
	}
	got := nodes[1]
	if got.Unrecorded || len(got.Groups) != 1 {
		t.Fatalf("node = %+v, want one group and no unrecorded hold", got)
	}
	// 7 devices are left, 3 are held whole and the share of half a device takes 1.
	g := got.Groups[0]
	if g.Model == nil || *g.Model != *gpufit.ModelID(model) || g.Total != 7 || g.Free() != 3 || g.ShareableFree.Cmp(big.NewRat(7*memory/2, 1)) != 0 {
		t.Errorf("group = %+v (free %d), want 7 in all, 3 free and 3.5 devices of shareable memory", g, g.Free())
	}
}
