package sessionstoretest

import (
	"context"
	"net/netip"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// Fixture inserts rows into a test database: any number of domains, projects, users and resource
// groups, each with its node in the permission graph and the relations and policies a test sets,
// agents, and the sessions, kernels and allocations under them. World is the one fixed set of
// rows; a test uses World or Fixture on a database, as both insert the slot types cpu and mem.
type Fixture struct {
	T    *testing.T
	Pool *pgxpool.Pool
	// Slots maps the slot name to the id of its slot type.
	Slots map[string]uuid.UUID
}

// NewFixture returns a Fixture with the slot types cpu and mem.
func NewFixture(t *testing.T, pool *pgxpool.Pool) *Fixture {
	t.Helper()
	f := &Fixture{T: t, Pool: pool, Slots: map[string]uuid.UUID{}}
	for _, name := range []string{"cpu", "mem"} {
		f.Slot(name)
	}
	return f
}

// named are the named arguments of a statement.
type named = pgx.NamedArgs

func (f *Fixture) exec(sql string, a named) {
	f.T.Helper()
	if _, err := f.Pool.Exec(f.T.Context(), sql, a); err != nil {
		f.T.Fatalf("%s: %v", sql, err)
	}
}

// id runs a statement that returns one uuid.
func (f *Fixture) id(sql string, a named) uuid.UUID {
	f.T.Helper()
	var id uuid.UUID
	if err := f.Pool.QueryRow(f.T.Context(), sql, a).Scan(&id); err != nil {
		f.T.Fatalf("%s: %v", sql, err)
	}
	return id
}

// Slot inserts a slot type of the name when there is none and returns its id.
func (f *Fixture) Slot(name string) uuid.UUID {
	f.T.Helper()
	f.exec(`INSERT INTO resource_slot_types (slot_name, slot_type) SELECT @name::varchar, 'count'
		WHERE NOT EXISTS (SELECT 1 FROM resource_slot_types WHERE slot_name = @name::varchar)`, named{"name": name})
	id := f.id(`SELECT id FROM resource_slot_types WHERE slot_name = @name`, named{"name": name})
	f.Slots[name] = id
	return id
}

// VFolder inserts a vfolder of the project.
func (f *Fixture) VFolder(project entity.ProjectID) uuid.UUID {
	f.T.Helper()
	return f.id(`INSERT INTO vfolders (name, project_id, unmanaged_path, quota_scope_id, usage_mode, cloneable, default_mount_permission, state)
		VALUES ('vf-'||gen_random_uuid()::text, @project, '/mnt/vf', 'user:x', 'general', false, 'rw', 'ready') RETURNING id`, named{"project": project.UUID()})
}

// Provision gives the entity its node in the permission graph, owned by the scopes.
func (f *Fixture) Provision(id entity.RuntimeID, createdIn ...entity.RuntimeID) {
	f.T.Helper()
	err := pgx.BeginFunc(f.T.Context(), f.Pool, func(tx pgx.Tx) error {
		return graph.New().ProvisionIn(f.T.Context(), tx, id, createdIn)
	})
	if err != nil {
		f.T.Fatal(err)
	}
}

// Domain inserts a domain.
func (f *Fixture) Domain() entity.DomainID {
	f.T.Helper()
	d := entity.NewID[entity.DomainKind](f.id(`INSERT INTO domains (name, state) VALUES ('d-'||gen_random_uuid()::text, 'ready') RETURNING id`, nil))
	f.Provision(d.Runtime())
	return d
}

// Project inserts a project of the domain.
func (f *Fixture) Project(domain entity.DomainID) entity.ProjectID {
	f.T.Helper()
	policy := "pp-" + uuid.Must(uuid.NewV7()).String()
	f.exec(`INSERT INTO project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES (@policy, 0, 0, 0)`, named{"policy": policy})
	p := entity.NewID[entity.ProjectKind](f.id(`INSERT INTO projects (domain_id, name, type, state, total_resource_slots, allowed_vfolder_hosts, resource_policy)
		VALUES (@domain, 'p-'||gen_random_uuid()::text, 'general', 'ready', '{}', '{}', @policy) RETURNING id`, named{"domain": domain.UUID(), "policy": policy}))
	f.Provision(p.Runtime(), domain.Runtime())
	return p
}

// User inserts a user of the domain.
func (f *Fixture) User(domain entity.DomainID) entity.UserID {
	f.T.Helper()
	policy := "up-" + uuid.Must(uuid.NewV7()).String()
	f.exec(`INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES (@policy, 0, 0, 0, 0)`, named{"policy": policy})
	u := entity.NewID[entity.UserKind](f.id(`WITH rp AS (INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id),
		sp AS (INSERT INTO storage_policies (name) VALUES (gen_random_uuid()::text) RETURNING id)
		INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id)
		SELECT 'u-'||gen_random_uuid()::text, gen_random_uuid()::text||'@example.com', @domain, 'user', @policy, false, rp.id, sp.id FROM rp, sp RETURNING id`,
		named{"domain": domain.UUID(), "policy": policy}))
	f.Provision(u.Runtime(), domain.Runtime())
	return u
}

// Group inserts a public resource group.
func (f *Fixture) Group(name string) entity.ResourceGroupID {
	f.T.Helper()
	suffix := uuid.Must(uuid.NewV7()).String()
	profile := f.id(`INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES (@name, 'fifo', '{}') RETURNING id`, named{"name": "sp-" + name + "-" + suffix})
	g := entity.NewID[entity.ResourceGroupKind](f.id(`INSERT INTO resource_groups (name, is_public, scheduling_profile_id) VALUES (@name, true, @profile) RETURNING id`,
		named{"name": name + "-" + suffix, "profile": profile}))
	f.Provision(g.Runtime())
	return g
}

// Deactivate makes the resource group inactive.
func (f *Fixture) Deactivate(group entity.ResourceGroupID) {
	f.T.Helper()
	f.exec(`UPDATE resource_groups SET is_active = false WHERE id = @id`, named{"id": group.UUID()})
}

// Disable makes the slot type inactive.
func (f *Fixture) Disable(slot string) {
	f.T.Helper()
	f.exec(`UPDATE resource_slot_types SET enabled = false WHERE slot_name = @name`, named{"name": slot})
}

// Preset inserts a resource preset of the resource group asking the quantity of each slot.
func (f *Fixture) Preset(name string, group entity.ResourceGroupID, slots map[string]int) {
	f.T.Helper()
	id := f.id(`INSERT INTO resource_presets (name, resource_group_id) VALUES (@name, @group) RETURNING id`, named{"name": name, "group": group.UUID()})
	for slot, quantity := range slots {
		f.exec(`INSERT INTO resource_preset_slots (resource_preset_id, resource_slot_type_id, quantity) VALUES (@preset, @slot, @quantity)`,
			named{"preset": id, "slot": f.Slots[slot], "quantity": quantity})
	}
}

// Agent inserts an alive, schedulable agent of the resource group.
func (f *Fixture) Agent(group entity.ResourceGroupID) entity.AgentID {
	f.T.Helper()
	id := f.id(`INSERT INTO agents (name, resource_group_id, version, architecture) VALUES ('agent-'||gen_random_uuid()::text, @group, '1', 'x86_64') RETURNING id`,
		named{"group": group.UUID()})
	f.exec(`INSERT INTO runtime_objects (external_kind, external_id, target_type, target_id, observed_state, observed_at, observed)
		VALUES ('node', @id::uuid::text, 'agent', @id::uuid, 'alive', now(), '{}')`, named{"id": id})
	a := entity.NewID[entity.AgentKind](id)
	f.Provision(a.Runtime())
	return a
}

// Capacity gives the agent a capacity of the slot with nothing taken.
func (f *Fixture) Capacity(agent entity.AgentID, slot string, capacity int) {
	f.T.Helper()
	f.exec(`INSERT INTO agent_resources (agent_id, resource_slot_type_id, capacity) VALUES (@agent, @slot, @capacity)`,
		named{"agent": agent.UUID(), "slot": f.Slots[slot], "capacity": capacity})
}

// SessionSpec is a session to insert: a running session of the user in the project and the
// resource group.
type SessionSpec struct {
	Project entity.ProjectID
	User    entity.UserID
	Group   entity.ResourceGroupID
	Name    string
	// State is the state of the session; the empty state is running.
	State string
}

// Session inserts a session and its node under the project.
func (f *Fixture) Session(s SessionSpec) entity.SessionID {
	f.T.Helper()
	if s.State == "" {
		s.State = "running"
	}
	if s.Name == "" {
		s.Name = "s-" + uuid.Must(uuid.NewV7()).String()
	}
	sid := entity.NewID[entity.SessionKind](f.id(`INSERT INTO sessions (name, session_type, tier, cluster_size, resource_group_id, project_id, user_id, state, agent_selection_policy, handler_options, desired_state, terminated_at, state_changed_at, updated_at)
		VALUES (@name, 'interactive', 0, 1, @group, @project, @user, @state::varchar, 'strict', '{}', 'running', CASE WHEN @state::varchar IN ('terminated', 'cancelled') THEN now() END, now(), now()) RETURNING id`,
		named{"name": s.Name, "group": s.Group.UUID(), "project": s.Project.UUID(), "user": s.User.UUID(), "state": s.State}))
	f.Provision(sid.Runtime(), s.Project.Runtime())
	return sid
}

// KernelSpec is a kernel to insert under a session. A nil Agent is a kernel that is not placed.
type KernelSpec struct {
	Session entity.SessionID
	Agent   *entity.AgentID
	// State is the state of the kernel; the empty state is running.
	State string
	// Earlier marks a kernel of an earlier run: it is not current. A kernel in the state
	// terminated or cancelled has its terminated_at set.
	Earlier bool
}

// Kernel inserts a kernel, with a kernel group of the session when it has none, and returns the
// kernel and its kernel group.
func (f *Fixture) Kernel(k KernelSpec) (kernelID, groupID uuid.UUID) {
	f.T.Helper()
	if k.State == "" {
		k.State = "running"
	}
	rows, err := f.Pool.Query(f.T.Context(), `SELECT id FROM kernel_groups WHERE session_id = @session`, named{"session": k.Session.UUID()})
	if err != nil {
		f.T.Fatal(err)
	}
	groups, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		f.T.Fatal(err)
	}
	if len(groups) > 0 {
		groupID = groups[0]
	} else {
		groupID = f.id(`INSERT INTO kernel_groups (session_id, role, replica_count) VALUES (@session, 'main', 1) RETURNING id`, named{"session": k.Session.UUID()})
	}
	var agent *uuid.UUID
	if k.Agent != nil {
		a := k.Agent.UUID()
		agent = &a
	}
	kernelID = f.id(`INSERT INTO kernels (session_id, kernel_group_id, agent_id, cluster_idx, local_rank, cluster_hostname, state, is_current, terminated_at, state_changed_at, updated_at)
		VALUES (@session, @group, @agent, 1, 0, 'main1', @state::varchar, NOT @earlier::bool, CASE WHEN @state::varchar IN ('terminated', 'cancelled') THEN now() END, now(), now()) RETURNING id`,
		named{"session": k.Session.UUID(), "group": groupID, "agent": agent, "state": k.State, "earlier": k.Earlier})
	return kernelID, groupID
}

// Allocate inserts an allocation of the quantity of the slot requested by the kernel.
func (f *Fixture) Allocate(kernel uuid.UUID, slot string, requested int) {
	f.T.Helper()
	f.exec(`INSERT INTO resource_allocations (kernel_id, requested, resource_slot_type_id) VALUES (@kernel, @requested, @slot)`,
		named{"kernel": kernel, "requested": requested, "slot": f.Slots[slot]})
}

// Policy inserts a resource policy whose unlisted slots take defaultForUnspecified (LIMITED or
// UNLIMITED).
func (f *Fixture) Policy(defaultForUnspecified string) entity.ResourcePolicyID {
	f.T.Helper()
	return entity.NewID[entity.ResourcePolicyKind](f.id(`INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, @default) RETURNING id`,
		named{"default": defaultForUnspecified}))
}

// Limit sets the total limit of the slot in the policy; a nil quantity is no limit.
func (f *Fixture) Limit(policy entity.ResourcePolicyID, slot string, quantity *string) {
	f.T.Helper()
	f.exec(`INSERT INTO resource_policy_slots (resource_policy_id, resource_slot_type_id, limit_type, quantity) VALUES (@policy, @slot, 'total', @quantity::numeric)`,
		named{"policy": policy.UUID(), "slot": f.Slots[slot], "quantity": quantity})
}

// SetPolicy gives the user, the project or the domain the policy for every resource group.
func (f *Fixture) SetPolicy(scope entity.RuntimeID, policy entity.ResourcePolicyID) {
	f.T.Helper()
	table := map[entity.Type]string{
		entity.UserKind{}.Type(): "users", entity.ProjectKind{}.Type(): "projects", entity.DomainKind{}.Type(): "domains",
	}[scope.Type]
	f.exec(`UPDATE `+table+` SET resource_policy_id = @policy WHERE id = @id`, named{"id": scope.UUID, "policy": policy.UUID()})
}

// AssignPolicy gives the user, the project or the domain the policy in the resource group.
func (f *Fixture) AssignPolicy(scope entity.RuntimeID, group entity.ResourceGroupID, policy entity.ResourcePolicyID) {
	f.T.Helper()
	table := map[entity.Type][2]string{
		entity.UserKind{}.Type():    {"user_resource_group_assignments", "user_id"},
		entity.ProjectKind{}.Type(): {"project_resource_group_assignments", "project_id"},
		entity.DomainKind{}.Type():  {"domain_resource_group_assignments", "domain_id"},
	}[scope.Type]
	f.exec(`INSERT INTO `+table[0]+` (`+table[1]+`, resource_group_id, resource_policy_id) VALUES (@scope, @group, @policy)`,
		named{"scope": scope.UUID, "group": group.UUID(), "policy": policy.UUID()})
}

// Relate assigns the resource group to the user, the project or the domain.
func (f *Fixture) Relate(scope entity.RuntimeID, group entity.ResourceGroupID) {
	f.T.Helper()
	table := map[entity.Type][2]string{
		entity.UserKind{}.Type():    {"user_resource_group_relations", "user_id"},
		entity.ProjectKind{}.Type(): {"project_resource_group_relations", "project_id"},
		entity.DomainKind{}.Type():  {"domain_resource_group_relations", "domain_id"},
	}[scope.Type]
	f.exec(`INSERT INTO `+table[0]+` (`+table[1]+`, resource_group_id) VALUES (@scope, @group)`, named{"scope": scope.UUID, "group": group.UUID()})
}

// Member enrols the user in the project as production does: a share capped to the READ.
func (f *Fixture) Member(user entity.UserID, project entity.ProjectID) {
	f.T.Helper()
	err := pgx.BeginFunc(f.T.Context(), f.Pool, func(tx pgx.Tx) error {
		return graph.New().ResetShare(f.T.Context(), tx, graph.Link{Scope: project.Runtime(), Entity: user.Runtime()}, rbac.PermissionRead)
	})
	if err != nil {
		f.T.Fatal(err)
	}
}

// Share shares the entity with the user under a cap of the permission; 0 is a cap of no bit.
func (f *Fixture) Share(id entity.RuntimeID, user entity.UserID, perm rbac.Permission) {
	f.T.Helper()
	err := pgx.BeginFunc(f.T.Context(), f.Pool, func(tx pgx.Tx) error {
		return graph.New().ResetShare(f.T.Context(), tx, graph.Link{Scope: user.Runtime(), Entity: id}, perm)
	})
	if err != nil {
		f.T.Fatal(err)
	}
}

// Grant gives the user a role in the scope that holds the permission on every entity of the type.
func (f *Fixture) Grant(user entity.UserID, scope entity.RuntimeID, on entity.Type, perm rbac.Permission) {
	f.T.Helper()
	role := f.id(`INSERT INTO roles (name, source, state, scope_type, scope_id) VALUES (@name, 'custom', 'ready', @scope_type, @scope_id) RETURNING id`,
		named{"name": "role-" + uuid.Must(uuid.NewV7()).String(), "scope_type": string(scope.Type), "scope_id": scope.UUID})
	f.exec(`INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES (@role, @on, @perm, true)`,
		named{"role": role, "on": string(on), "perm": int16(perm)})
	f.exec(`INSERT INTO role_user_relations (user_id, role_id) VALUES (@user, @role)`, named{"user": user.UUID(), "role": role})
}

// Actor returns a context whose acting user is the user with the system role.
func Actor(user entity.UserID, role rbac.SystemRole) context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: user, Role: role}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

// Gate returns a gate over the permission graph of the database.
func (f *Fixture) Gate() *rbacstore.Gate {
	f.T.Helper()
	singletons, err := rbacstore.LoadSingletons(f.T.Context(), f.Pool)
	if err != nil {
		f.T.Fatal(err)
	}
	return rbacstore.NewGate(rbacstore.NewReader(), singletons)
}
