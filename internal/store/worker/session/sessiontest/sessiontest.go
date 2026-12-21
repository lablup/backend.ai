// Package sessiontest builds the rows the tests of the session worker read: agents with
// capacity, resource policies and their assignments, and pending sessions.
package sessiontest

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// CPUPerSession is the cpu each session of AddSession asks.
const CPUPerSession = 2

// Env is a database with a slot type, two resource groups, a user, a project and its domain.
type Env struct {
	T       *testing.T
	Pool    *pgxpool.Pool
	Slot    uuid.UUID
	GroupA  uuid.UUID
	GroupB  uuid.UUID
	User    uuid.UUID
	Project uuid.UUID
	Domain  uuid.UUID
}

// New returns an Env on the pool of a new database.
func New(t *testing.T, pool *pgxpool.Pool) *Env {
	t.Helper()
	e := &Env{
		T: t, Pool: pool,
		GroupA: uuid.Must(uuid.NewV7()), GroupB: uuid.Must(uuid.NewV7()),
		User: uuid.Must(uuid.NewV7()), Project: uuid.Must(uuid.NewV7()), Domain: uuid.Must(uuid.NewV7()),
	}
	// The migration 0073 made cpu as a required slot; the sessions of a test ask for the slots it names.
	if _, err := pool.Exec(t.Context(), `UPDATE resource_slot_types SET required = false WHERE slot_name IN ('cpu', 'mem')`); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(t.Context(), `SELECT id FROM resource_slot_types WHERE slot_name = 'cpu'`).Scan(&e.Slot); err != nil {
		t.Fatal(err)
	}
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `INSERT INTO domains (id, name, state) VALUES (@p1, @p2, 'ready')`, pgx.NamedArgs{"p1": e.Domain, "p2": "d-" + e.Domain.String()})
		policy := uuid.Must(uuid.NewV7())
		e.Exec(tx, `INSERT INTO resource_policies (id, name, default_for_unspecified) VALUES (@p1, @p2, 'UNLIMITED')`, pgx.NamedArgs{"p1": policy, "p2": "default-" + policy.String()})
		e.Exec(tx, `INSERT INTO users (id, username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id)
			VALUES (@p1, @p2, @p3, @p4, 'user', 'p', false, @p5, gen_random_uuid())`,
			pgx.NamedArgs{"p1": e.User, "p2": "u-" + e.User.String(), "p3": e.User.String() + "@example.com", "p4": e.Domain, "p5": policy})
		e.Exec(tx, `INSERT INTO projects (id, name, total_resource_slots, allowed_vfolder_hosts, resource_policy, type, domain_id)
			VALUES (@p1, @p2, '{}', '{}', 'default', 'general', @p3)`, pgx.NamedArgs{"p1": e.Project, "p2": "p-" + e.Project.String(), "p3": e.Domain})
	})
	return e
}

// Tx runs fn in a committed transaction that does not check the foreign keys, so a fixture
// names only the rows the test reads.
func (e *Env) Tx(fn func(tx pgx.Tx)) {
	e.T.Helper()
	err := pgx.BeginFunc(e.T.Context(), e.Pool, func(tx pgx.Tx) error {
		e.Exec(tx, `SET LOCAL session_replication_role = replica`, nil)
		fn(tx)
		return nil
	})
	if err != nil {
		e.T.Fatal(err)
	}
}

// Exec runs a statement of a fixture.
func (e *Env) Exec(tx pgx.Tx, sql string, args pgx.NamedArgs) {
	e.T.Helper()
	if _, err := tx.Exec(e.T.Context(), sql, args); err != nil {
		e.T.Fatalf("%s: %v", sql, err)
	}
}

// AddAgent adds an alive, schedulable agent of the group with cpu capacity.
func (e *Env) AddAgent(id, group uuid.UUID, cpu int) {
	e.T.Helper()
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `INSERT INTO agents (id, name, resource_group_id, version, architecture) VALUES (@p1, @p2, @p3, '1', 'x86_64')`, pgx.NamedArgs{"p1": id, "p2": "agent-" + id.String(), "p3": group})
		e.Exec(tx, `INSERT INTO agent_resources (agent_id, resource_slot_type_id, capacity) VALUES (@p1, @p2, @p3)`, pgx.NamedArgs{"p1": id, "p2": e.Slot, "p3": cpu})
		e.Exec(tx, `INSERT INTO runtime_objects (external_kind, external_id, target_type, target_id, observed_state, observed_at, observed)
			VALUES ('node', @p1, 'agent', @p2, 'alive', now(), '{}')`, pgx.NamedArgs{"p1": "agent-" + id.String(), "p2": id})
	})
}

// SetupProject sets the resource policy of the domain and of the project; an invalid id sets none.
func (e *Env) SetupProject(domainPolicy, projectPolicy uuid.NullUUID) {
	e.T.Helper()
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE domains SET resource_policy_id = @p2 WHERE id = @p1`, pgx.NamedArgs{"p1": e.Domain, "p2": domainPolicy})
		e.Exec(tx, `UPDATE projects SET resource_policy_id = @p2 WHERE id = @p1`, pgx.NamedArgs{"p1": e.Project, "p2": projectPolicy})
	})
}

// Policy adds a resource policy of at most n concurrent sessions and returns its id.
func (e *Env) Policy(n int) uuid.UUID {
	e.T.Helper()
	id := uuid.Must(uuid.NewV7())
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `INSERT INTO resource_policies (id, name, default_for_unspecified, max_concurrent_sessions) VALUES (@p1, @p2, 'UNLIMITED', @p3)`, pgx.NamedArgs{"p1": id, "p2": "limit-" + id.String(), "p3": n})
	})
	return id
}

// Valid wraps a policy id for SetupProject.
func Valid(id uuid.UUID) uuid.NullUUID { return uuid.NullUUID{UUID: id, Valid: true} }

// LimitUser gives the user a policy of at most n concurrent sessions in the group.
func (e *Env) LimitUser(group uuid.UUID, n int) {
	e.T.Helper()
	policy := e.Policy(n)
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `INSERT INTO user_resource_group_assignments (user_id, resource_group_id, resource_policy_id) VALUES (@p1, @p2, @p3)`, pgx.NamedArgs{"p1": e.User, "p2": group, "p3": policy})
	})
}

// LimitProject gives the project a policy of at most n concurrent sessions in the group.
func (e *Env) LimitProject(group uuid.UUID, n int) {
	e.T.Helper()
	policy := e.Policy(n)
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `INSERT INTO project_resource_group_assignments (project_id, resource_group_id, resource_policy_id) VALUES (@p1, @p2, @p3)`, pgx.NamedArgs{"p1": e.Project, "p2": group, "p3": policy})
	})
}

// LimitDomain gives the domain a policy of at most n concurrent sessions in the group.
func (e *Env) LimitDomain(group uuid.UUID, n int) {
	e.T.Helper()
	policy := e.Policy(n)
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `INSERT INTO domain_resource_group_assignments (domain_id, resource_group_id, resource_policy_id) VALUES (@p1, @p2, @p3)`, pgx.NamedArgs{"p1": e.Domain, "p2": group, "p3": policy})
	})
}

// AddSession adds a pending session of the user in the group with one kernel of CPUPerSession cpu.
func (e *Env) AddSession(group uuid.UUID, name string) (sessionID, kernelID uuid.UUID) {
	e.T.Helper()
	sessionID, kernelID = uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	groupID := uuid.Must(uuid.NewV7())
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `INSERT INTO sessions (id, name, session_type, tier, cluster_size, resource_group_id, project_id, user_id, state, agent_selection_policy, handler_options, desired_state, state_changed_at, updated_at)
			VALUES (@p1, @p2, 'interactive', 0, 1, @p3, @p4, @p5, 'pending', 'strict', '{}', 'running', now(), now())`, pgx.NamedArgs{"p1": sessionID, "p2": name, "p3": group, "p4": e.Project, "p5": e.User})
		e.Exec(tx, `INSERT INTO kernel_groups (id, session_id, role, replica_count, image_name, architecture) VALUES (@p1, @p2, 'main', 1, 'img', 'x86_64')`, pgx.NamedArgs{"p1": groupID, "p2": sessionID})
		e.Exec(tx, `INSERT INTO kernels (id, session_id, kernel_group_id, cluster_idx, local_rank, cluster_hostname, state, state_changed_at, updated_at)
			VALUES (@p1, @p2, @p3, 1, 0, 'main1', 'pending', now(), now())`, pgx.NamedArgs{"p1": kernelID, "p2": sessionID, "p3": groupID})
		e.Exec(tx, `INSERT INTO resource_allocations (kernel_id, requested, resource_slot_type_id) VALUES (@p1, @p2, @p3)`, pgx.NamedArgs{"p1": kernelID, "p2": CPUPerSession, "p3": e.Slot})
	})
	return sessionID, kernelID
}

// State returns the state of the session.
func (e *Env) State(id uuid.UUID) string {
	e.T.Helper()
	var s string
	if err := e.Pool.QueryRow(e.T.Context(), `SELECT state FROM sessions WHERE id = $1`, id).Scan(&s); err != nil {
		e.T.Fatal(err)
	}
	return s
}

// Occupied returns the reserved and the used cpu of the agent.
func (e *Env) Occupied(agent uuid.UUID) (reserved, used int) {
	e.T.Helper()
	err := e.Pool.QueryRow(e.T.Context(), `SELECT reserved::int, used::int FROM agent_resources WHERE agent_id = $1 AND resource_slot_type_id = $2`, agent, e.Slot).Scan(&reserved, &used)
	if err != nil {
		e.T.Fatal(err)
	}
	return reserved, used
}

// NewSlot adds a slot type and returns its id. A slot type of the name that exists (cpu and mem
// come with the migration 0073) is returned as it is.
func (e *Env) NewSlot(name string) uuid.UUID {
	e.T.Helper()
	id := uuid.Must(uuid.NewV7())
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `INSERT INTO resource_slot_types (id, slot_name, slot_type) VALUES (@p1, @p2, 'count') ON CONFLICT (slot_name) DO NOTHING`, pgx.NamedArgs{"p1": id, "p2": name})
	})
	if err := e.Pool.QueryRow(e.T.Context(), `SELECT id FROM resource_slot_types WHERE slot_name = $1`, name).Scan(&id); err != nil {
		e.T.Fatal(err)
	}
	return id
}

// GiveCapacity gives the agent a capacity of the slot.
func (e *Env) GiveCapacity(agent, slot uuid.UUID, capacity int) {
	e.T.Helper()
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `INSERT INTO agent_resources (agent_id, resource_slot_type_id, capacity) VALUES (@p1, @p2, @p3)`, pgx.NamedArgs{"p1": agent, "p2": slot, "p3": capacity})
	})
}

// Ask adds an allocation of the quantity of the slot to the kernel.
func (e *Env) Ask(kernel, slot uuid.UUID, quantity int) {
	e.T.Helper()
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `INSERT INTO resource_allocations (kernel_id, requested, resource_slot_type_id) VALUES (@p1, @p2, @p3)`, pgx.NamedArgs{"p1": kernel, "p2": quantity, "p3": slot})
	})
}

// AddKernel adds a pending kernel to the session, as the index-th one, asking CPUPerSession cpu.
func (e *Env) AddKernel(sessionID uuid.UUID, index int) uuid.UUID {
	e.T.Helper()
	id := uuid.Must(uuid.NewV7())
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `INSERT INTO kernels (id, session_id, kernel_group_id, cluster_idx, local_rank, cluster_hostname, state, state_changed_at, updated_at)
			SELECT @p1, @p2, g.id, @p3::int, @p3::int, 'sub' || @p3::int::text, 'pending', now(), now() FROM kernel_groups g WHERE g.session_id = @p2`, pgx.NamedArgs{"p1": id, "p2": sessionID, "p3": index})
		e.Exec(tx, `INSERT INTO resource_allocations (kernel_id, requested, resource_slot_type_id) VALUES (@p1, @p2, @p3)`, pgx.NamedArgs{"p1": id, "p2": CPUPerSession, "p3": e.Slot})
		e.Exec(tx, `UPDATE sessions SET cluster_size = (SELECT count(*) FROM kernels WHERE session_id = @p1) WHERE id = @p1`, pgx.NamedArgs{"p1": sessionID})
	})
	return id
}

// SetClusterMode sets the cluster mode of the session.
func (e *Env) SetClusterMode(sessionID uuid.UUID, mode string) {
	e.T.Helper()
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE sessions SET cluster_mode = @p2 WHERE id = @p1`, pgx.NamedArgs{"p1": sessionID, "p2": mode})
	})
}

// OccupiedOf returns the reserved quantity of the slot on the agent.
func (e *Env) OccupiedOf(agent, slot uuid.UUID) int {
	e.T.Helper()
	var n int
	err := e.Pool.QueryRow(e.T.Context(), `SELECT reserved::int FROM agent_resources WHERE agent_id = $1 AND resource_slot_type_id = $2`, agent, slot).Scan(&n)
	if err != nil {
		e.T.Fatal(err)
	}
	return n
}

// KernelState returns the state of the kernel.
func (e *Env) KernelState(id uuid.UUID) string {
	e.T.Helper()
	var s string
	if err := e.Pool.QueryRow(e.T.Context(), `SELECT state FROM kernels WHERE id = $1`, id).Scan(&s); err != nil {
		e.T.Fatal(err)
	}
	return s
}

// Observe adds the runtime object of the kernel in the state, with the body as what it observed.
func (e *Env) Observe(kernel uuid.UUID, state, body string) {
	e.T.Helper()
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `INSERT INTO runtime_objects (external_kind, external_id, target_type, target_id, observed_state, observed_at, observed)
			VALUES ('kernel', @p1::uuid::text, 'kernel', @p1::uuid, @p2, now() - interval '1 minute', @p3::jsonb)`, pgx.NamedArgs{"p1": kernel, "p2": state, "p3": body})
	})
}

// ObservedState returns the observed state of the runtime object of the kernel.
func (e *Env) ObservedState(kernel uuid.UUID) string {
	e.T.Helper()
	var s string
	err := e.Pool.QueryRow(e.T.Context(), `SELECT observed_state FROM runtime_objects WHERE external_kind = 'kernel' AND target_id = $1`, kernel).Scan(&s)
	if err != nil {
		e.T.Fatal(err)
	}
	return s
}

// SetUserPolicy sets the resource policy of the user for every resource group.
func (e *Env) SetUserPolicy(policy uuid.UUID) {
	e.T.Helper()
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE users SET resource_policy_id = @p2 WHERE id = @p1`, pgx.NamedArgs{"p1": e.User, "p2": policy})
	})
}

// AddLocalMount mounts a new ready vfolder named `.local`, on a new storage volume, of the project
// (a general project, not a personal one) in the kernel group of the session, and returns the
// vfolder.
func (e *Env) AddLocalMount(sessionID uuid.UUID) uuid.UUID {
	e.T.Helper()
	vfolderID := uuid.Must(uuid.NewV7())
	e.Tx(func(tx pgx.Tx) {
		volume := uuid.Must(uuid.NewV7())
		e.Exec(tx, `INSERT INTO storage_volumes (id, name) VALUES (@p1, @p2)`, pgx.NamedArgs{"p1": volume, "p2": "v-" + volume.String()})
		e.Exec(tx, `INSERT INTO vfolders (id, name, project_id, quota_scope_id, default_mount_permission, storage_volume_id, state)
			VALUES (@p1, '.local', @p2, 'project:' || @p2::uuid::text, 'rw', @p3, 'ready')`, pgx.NamedArgs{"p1": vfolderID, "p2": e.Project, "p3": volume})
		e.Exec(tx, `INSERT INTO kernel_group_vfolder_mounts (kernel_group_id, vfolder_id, subpath, mount_destination, mount_perm)
			SELECT g.id, @p1, '', '/home/work/.local', 'rw' FROM kernel_groups g WHERE g.session_id = @p2`, pgx.NamedArgs{"p1": vfolderID, "p2": sessionID})
	})
	return vfolderID
}

// AddUserDirectory adds the row of the user directory of the user of the Env in the vfolder, in the
// state, and the runtime object of its operation in the observed state with the body as what it
// observed; an empty observed state adds no object.
func (e *Env) AddUserDirectory(vfolderID uuid.UUID, state, observed, body string) {
	e.T.Helper()
	id := uuid.Must(uuid.NewV7())
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `INSERT INTO vfolder_user_directories (id, vfolder_id, user_id, state) VALUES (@p1, @p2, @p3, @p4)`,
			pgx.NamedArgs{"p1": id, "p2": vfolderID, "p3": e.User, "p4": state})
		if observed == "" {
			return
		}
		e.Exec(tx, `INSERT INTO runtime_objects (external_kind, external_id, target_type, target_id, observed_state, observed_at, observed)
			VALUES ('storage_operation', 'create_user_directory:' || @p1::uuid::text || ':' || @p2::uuid::text, 'user_directory', @p3, @p4, now(), @p5::jsonb)`,
			pgx.NamedArgs{"p1": vfolderID, "p2": e.User, "p3": id, "p4": observed, "p5": body})
	})
}

// SetUserDirectoryState sets the state of the user directory of the user of the Env in the vfolder.
func (e *Env) SetUserDirectoryState(vfolderID uuid.UUID, state string) {
	e.T.Helper()
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE vfolder_user_directories SET state = @p3 WHERE vfolder_id = @p1 AND user_id = @p2`, pgx.NamedArgs{"p1": vfolderID, "p2": e.User, "p3": state})
	})
}
