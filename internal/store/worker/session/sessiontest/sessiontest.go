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

// Env is a database with a slot type, two resource groups, a user and a project.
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
		T: t, Pool: pool, Slot: uuid.Must(uuid.NewV7()),
		GroupA: uuid.Must(uuid.NewV7()), GroupB: uuid.Must(uuid.NewV7()),
		User: uuid.Must(uuid.NewV7()), Project: uuid.Must(uuid.NewV7()), Domain: uuid.Must(uuid.NewV7()),
	}
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `INSERT INTO resource_slot_types (id, slot_name, slot_type) VALUES (@p1, 'cpu', 'count')`, pgx.NamedArgs{"p1": e.Slot})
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

// SetupProject adds the domain and the project of the sessions, with the resource policy of
// each when it is valid.
func (e *Env) SetupProject(domainPolicy, projectPolicy uuid.NullUUID) {
	e.T.Helper()
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `INSERT INTO domains (id, name, state, resource_policy_id) VALUES (@p1, @p2, 'ready', @p3)`, pgx.NamedArgs{"p1": e.Domain, "p2": "d-" + e.Domain.String(), "p3": domainPolicy})
		e.Exec(tx, `INSERT INTO projects (id, name, total_resource_slots, allowed_vfolder_hosts, resource_policy, type, domain_id, resource_policy_id)
			VALUES (@p1, @p2, '{}', '{}', 'default', 'general', @p3, @p4)`, pgx.NamedArgs{"p1": e.Project, "p2": "p-" + e.Project.String(), "p3": e.Domain, "p4": projectPolicy})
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
