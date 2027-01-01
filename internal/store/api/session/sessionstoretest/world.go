// Package sessionstoretest inserts the rows the tests of the session store and of the stores of
// its fields read, with every foreign key: a domain, a project, a user, a resource group,
// agents, images and sessions. World is one fixed set of rows; Fixture builds the rows a test
// names, with the permission graph and the resource policies.
package sessionstoretest

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// World is the rows a session refers to, inserted with every foreign key: a domain, a project
// of it, a user of the domain, a resource group the three may use, the slot types cpu, mem and
// cuda.mem and an image.
type World struct {
	Pool    *pgxpool.Pool
	Domain  uuid.UUID
	Project uuid.UUID
	User    uuid.UUID
	Group   uuid.UUID
	Profile uuid.UUID
	CPU     uuid.UUID
	Mem     uuid.UUID
	// CudaMem is the slot type cuda.mem.
	CudaMem uuid.UUID
	Image   uuid.UUID
}

// args is the named arguments of a call, or none.
func args(named []pgx.NamedArgs) pgx.NamedArgs {
	if len(named) == 0 {
		return nil
	}
	return named[0]
}

// Scan runs a query of one id.
func (w *World) Scan(t *testing.T, dest *uuid.UUID, sql string, named ...pgx.NamedArgs) {
	t.Helper()
	if err := w.Pool.QueryRow(t.Context(), sql, args(named)).Scan(dest); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// Scan2 runs a query of one int32.
func (w *World) Scan2(t *testing.T, dest *int32, sql string, named ...pgx.NamedArgs) {
	t.Helper()
	if err := w.Pool.QueryRow(t.Context(), sql, args(named)).Scan(dest); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// Exec runs a statement.
func (w *World) Exec(t *testing.T, sql string, named ...pgx.NamedArgs) {
	t.Helper()
	if _, err := w.Pool.Exec(t.Context(), sql, args(named)); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// New inserts the rows on the pool of a new database.
func New(t *testing.T, pool *pgxpool.Pool) *World {
	t.Helper()
	w := &World{Pool: pool}
	// dbtest.New has cpu and mem as required slots; the sessions of a test ask for the slots it names.
	w.Exec(t, `UPDATE resource_slot_types SET required = false WHERE slot_name IN ('cpu', 'mem')`)
	w.slotType(t, &w.CPU, "cpu", "count")
	w.slotType(t, &w.Mem, "mem", "bytes")
	// As the migrations make it: the results order the slots by the rank.
	w.Exec(t, `INSERT INTO resource_slot_types (slot_name, slot_type, display_name, description, display_unit, display_icon, rank, number_format_binary)
		VALUES ('cuda.mem', 'bytes', 'GPU', 'CUDA-capable GPU memory', 'GiB', 'nvidia', 300, true) ON CONFLICT (slot_name) DO NOTHING`)
	w.slotType(t, &w.CudaMem, "cuda.mem", "bytes")
	w.Scan(t, &w.Domain, `INSERT INTO domains (name, state) VALUES ('d-'||gen_random_uuid()::text, 'ready') RETURNING id`)
	w.Exec(t, `INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count) VALUES ('up', 0, 0, 0, 0)`)
	w.User = w.NewUser(t)
	w.Exec(t, `INSERT INTO project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ('pp', 0, 0, 0)`)
	w.Scan(t, &w.Project, `INSERT INTO projects (domain_id, name, type, state, total_resource_slots, allowed_vfolder_hosts, resource_policy)
		VALUES (@p1, 'p-'||gen_random_uuid()::text, 'general', 'ready', '{}', '{}', 'pp') RETURNING id`, pgx.NamedArgs{"p1": w.Domain})
	w.Scan(t, &w.Profile, `INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES ('sp-'||gen_random_uuid()::text, 'fifo', '{}') RETURNING id`)
	w.Group = w.NewGroup(t, true)
	w.Scan(t, &w.Image, `WITH r AS (INSERT INTO container_registries (registry_name, url, type) VALUES ('r-'||gen_random_uuid()::text, 'https://r.example.com', 'docker') RETURNING id),
		n AS (INSERT INTO container_registry_namespaces (registry_id, namespace) SELECT id, 'lib' FROM r RETURNING id)
		INSERT INTO images (name, registry, project, image, tag, namespace_id, architecture, config_digest, size_bytes, type, labels)
		SELECT 'img-'||gen_random_uuid()::text, 'registry.example.com', 'lib', 'python', 'latest', n.id, 'x86_64', repeat('a', 72), 1, 'COMPUTE', '{}'::json FROM n RETURNING id`)
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	domain := entity.RuntimeID{Type: entity.DomainKind{}.Type(), UUID: w.Domain}
	project := entity.RuntimeID{Type: entity.ProjectKind{}.Type(), UUID: w.Project}
	if err := graph.New().ProvisionGlobal(t.Context(), tx, domain); err != nil {
		t.Fatal(err)
	}
	if err := graph.New().ProvisionIn(t.Context(), tx, project, []entity.RuntimeID{domain}); err != nil {
		t.Fatal(err)
	}
	if err := graph.New().ProvisionIn(t.Context(), tx, entity.RuntimeID{Type: entity.UserKind{}.Type(), UUID: w.User}, []entity.RuntimeID{domain}); err != nil {
		t.Fatal(err)
	}
	if err := graph.New().ResetShare(t.Context(), tx, graph.Link{Scope: project, Entity: entity.RuntimeID{Type: entity.UserKind{}.Type(), UUID: w.User}}, rbac.PermissionRead); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	return w
}

// slotType inserts the slot type of the name unless one exists and reads its id.
func (w *World) slotType(t *testing.T, dest *uuid.UUID, name, kind string) {
	t.Helper()
	w.Exec(t, `INSERT INTO resource_slot_types (slot_name, slot_type) VALUES (@name, @kind) ON CONFLICT (slot_name) DO NOTHING`, pgx.NamedArgs{"name": name, "kind": kind})
	w.Scan(t, dest, `SELECT id FROM resource_slot_types WHERE slot_name = @name`, pgx.NamedArgs{"name": name})
}

// NewUser inserts a user of the domain and returns its id.
func (w *World) NewUser(t *testing.T) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	w.Scan(t, &id, `WITH rp AS (INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id),
		sp AS (INSERT INTO storage_policies (name, permissions) VALUES (gen_random_uuid()::text, '{mount-in-session}') RETURNING id)
		INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id)
		SELECT 'u-'||gen_random_uuid()::text, gen_random_uuid()::text||'@example.com', @p1::uuid, 'user', 'up', false, rp.id, sp.id FROM rp, sp RETURNING id`, pgx.NamedArgs{"p1": w.Domain})
	return id
}

// NewGroup inserts a resource group; usable lets the domain and the project use it.
func (w *World) NewGroup(t *testing.T, usable bool) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	w.Scan(t, &id, `INSERT INTO resource_groups (name, scheduling_profile_id) VALUES ('rg-'||gen_random_uuid()::text, @p1) RETURNING id`, pgx.NamedArgs{"p1": w.Profile})
	if usable {
		w.Relate(t, id)
	}
	return id
}

// Relate lets the domain and the project of the world use the resource group.
func (w *World) Relate(t *testing.T, group uuid.UUID) {
	t.Helper()
	w.Exec(t, `INSERT INTO domain_resource_group_relations (domain_id, resource_group_id) VALUES (@p1, @p2)`, pgx.NamedArgs{"p1": w.Domain, "p2": group})
	w.Exec(t, `INSERT INTO project_resource_group_relations (project_id, resource_group_id) VALUES (@p1, @p2)`, pgx.NamedArgs{"p1": w.Project, "p2": group})
}

// Agent inserts an alive, schedulable agent of the group with the capacity of each slot.
func (w *World) Agent(t *testing.T, group uuid.UUID, arch string, capacity map[uuid.UUID]string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	w.Scan(t, &id, `INSERT INTO agents (name, resource_group_id, version, architecture) VALUES ('agent-'||gen_random_uuid()::text, @p1, '1', @p2) RETURNING id`, pgx.NamedArgs{"p1": group, "p2": arch})
	w.Exec(t, `INSERT INTO runtime_objects (external_kind, external_id, target_type, target_id, observed_state, observed_at, observed)
		VALUES ('node', 'agent-'||@p1::uuid::text, 'agent', @p1::uuid, 'alive', now(), '{}')`, pgx.NamedArgs{"p1": id})
	for slot, q := range capacity {
		w.Exec(t, `INSERT INTO agent_resources (agent_id, resource_slot_type_id, capacity) VALUES (@p1, @p2, @p3)`, pgx.NamedArgs{"p1": id, "p2": slot, "p3": q})
	}
	return id
}

// GPUAgent is Agent with a GPU: the capacity of cuda.mem is the memory of the devices, and each
// device is recorded.
func (w *World) GPUAgent(t *testing.T, group uuid.UUID, devices int, memory string) uuid.UUID {
	t.Helper()
	id := w.Agent(t, group, "x86_64", map[uuid.UUID]string{w.CPU: "64"})
	w.Exec(t, `INSERT INTO agent_resources (agent_id, resource_slot_type_id, capacity)
		VALUES (@p1, @p2, @p3::numeric * @p4::numeric)`, pgx.NamedArgs{"p1": id, "p2": w.CudaMem, "p3": devices, "p4": memory})
	w.Exec(t, `INSERT INTO agent_devices (agent_id, driver, pool, device_name, memory, shareable)
		SELECT @p1, 'gpu.nvidia.com', 'p', uuid_generate_v7()::text, @p3, true FROM generate_series(1, @p2::int)`,
		pgx.NamedArgs{"p1": id, "p2": devices, "p3": memory})
	return id
}

// NewModel inserts a device model of memory GiB.
func (w *World) NewModel(t *testing.T, name string, memory int64) devicemodelentity.DeviceModelID {
	t.Helper()
	var model uuid.UUID
	w.Scan(t, &model, `INSERT INTO device_models (display_name, memory) VALUES (@p1, @p2) RETURNING id`, pgx.NamedArgs{"p1": name, "p2": memory << 30})
	return entity.NewID[devicemodelentity.Kind](model)
}

// ModelAgent is an agent of the group with count devices of a new model of memory GiB each; it
// returns the model.
func (w *World) ModelAgent(t *testing.T, name string, count int, memory int64) devicemodelentity.DeviceModelID {
	t.Helper()
	bytes := memory << 30
	model := w.NewModel(t, name, memory)
	agent := w.Agent(t, w.Group, "x86_64", map[uuid.UUID]string{w.CPU: "64"})
	w.Exec(t, `INSERT INTO agent_resources (agent_id, resource_slot_type_id, capacity) VALUES (@p1, @p2, @p3::numeric * @p4)`,
		pgx.NamedArgs{"p1": agent, "p2": w.CudaMem, "p3": bytes, "p4": count})
	w.Exec(t, `INSERT INTO agent_devices (agent_id, device_model_id, driver, pool, device_name, memory, shareable)
		SELECT @p1, @p2, 'gpu.nvidia.com', 'p', uuid_generate_v7()::text, @p3, true FROM generate_series(1, @p4::int)`,
		pgx.NamedArgs{"p1": agent, "p2": model.UUID(), "p3": bytes, "p4": count})
	return model
}

// ProvisionUser lets the sessions of the user be created.
func (w *World) ProvisionUser(t *testing.T) {
	t.Helper()
	user := entity.RuntimeID{Type: entity.UserKind{}.Type(), UUID: w.User}
	domain := entity.RuntimeID{Type: entity.DomainKind{}.Type(), UUID: w.Domain}
	if err := pgx.BeginFunc(t.Context(), w.Pool, func(tx pgx.Tx) error {
		return graph.New().ProvisionIn(t.Context(), tx, user, []entity.RuntimeID{domain})
	}); err != nil {
		t.Fatal(err)
	}
}

// Rows are the ids of a session, its kernel and its kernel group.
type Rows struct{ ID, Kernel, Group uuid.UUID }

// Session inserts a pending interactive session of the project and the user in the group with
// one kernel group, one kernel and one allocation of two cpu.
func (w *World) Session(t *testing.T, group uuid.UUID, name string) Rows {
	t.Helper()
	var id, kernel, kernelGroup uuid.UUID
	w.Scan(t, &id, `INSERT INTO sessions (name, session_type, tier, cluster_size, resource_group_id, project_id, user_id, state, agent_selection_policy, handler_options, desired_state, state_changed_at, updated_at)
		VALUES (@p1, 'interactive', 0, 1, @p2, @p3, @p4, 'pending', 'strict', '{}', 'running', now(), now()) RETURNING id`,
		pgx.NamedArgs{"p1": name, "p2": group, "p3": w.Project, "p4": w.User})
	w.Scan(t, &kernelGroup, `INSERT INTO kernel_groups (session_id, role, replica_count, image_name, architecture) VALUES (@p1, 'main', 1, 'img', 'x86_64') RETURNING id`, pgx.NamedArgs{"p1": id})
	w.Scan(t, &kernel, `INSERT INTO kernels (session_id, kernel_group_id, cluster_idx, local_rank, cluster_hostname, state, state_changed_at, updated_at)
		VALUES (@p1, @p2, 1, 0, 'main1', 'pending', now(), now()) RETURNING id`, pgx.NamedArgs{"p1": id, "p2": kernelGroup})
	w.Exec(t, `INSERT INTO resource_allocations (kernel_id, requested, resource_slot_type_id) VALUES (@p1, 2, @p2)`, pgx.NamedArgs{"p1": kernel, "p2": w.CPU})
	return Rows{ID: id, Kernel: kernel, Group: kernelGroup}
}
