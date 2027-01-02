package workeragent_test

import (
	"errors"
	"maps"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/groupcluster"
	workeragent "github.com/lablup/backend.ai/internal/store/worker/agent"
	leasestore "github.com/lablup/backend.ai/internal/store/worker/lease"
)

const leaseTTL = time.Minute

// heldLease is a lease a worker holds.
type heldLease struct{ worker.Lease }

type environmentFixture struct {
	pool   *pgxpool.Pool
	agents *workeragent.Store
	leases *leasestore.Store
	id     entity.ExecutionEnvironmentID
	group  entity.ResourceGroupID
	name   string
}

// newEnvironment inserts an execution environment with its resource group.
func newEnvironment(t *testing.T) *environmentFixture {
	t.Helper()
	pool := dbtest.New(t)
	agents, err := workeragent.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	leases, err := leasestore.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	f := &environmentFixture{pool: pool, agents: agents, leases: leases, name: "cluster-a"}
	f.group = f.resourceGroup(t, "k8s", true)
	var envID uuid.UUID
	if err := pool.QueryRow(t.Context(), `INSERT INTO execution_environments (name, kind) VALUES ('cluster-a', 'fake') RETURNING id`).Scan(&envID); err != nil {
		t.Fatal(err)
	}
	f.id = entity.NewID[entity.ExecutionEnvironmentKind](envID)
	f.join(t, f.group)
	return f
}

// join gives the group the environment.
func (f *environmentFixture) join(t *testing.T, group entity.ResourceGroupID) {
	t.Helper()
	if _, err := f.pool.Exec(t.Context(), `UPDATE resource_groups SET execution_environment_id = $1 WHERE id = $2`, f.id.UUID(), group.UUID()); err != nil {
		t.Fatal(err)
	}
}

// resourceGroup inserts a resource group with its permission graph node.
func (f *environmentFixture) resourceGroup(t *testing.T, name string, isDefault bool) entity.ResourceGroupID {
	t.Helper()
	var profile, id uuid.UUID
	if err := f.pool.QueryRow(t.Context(), `INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES ($1, 'fifo', '{}') RETURNING id`, "sp-"+name).Scan(&profile); err != nil {
		t.Fatal(err)
	}
	if err := f.pool.QueryRow(t.Context(), `INSERT INTO resource_groups (name, is_default, scheduling_profile_id) VALUES ($1, $2, $3) RETURNING id`, name, isDefault, profile).Scan(&id); err != nil {
		t.Fatal(err)
	}
	rg := entity.NewID[entity.ResourceGroupKind](id)
	if err := pgx.BeginFunc(t.Context(), f.pool, func(tx pgx.Tx) error { return graph.New().ProvisionGlobal(t.Context(), tx, rg.Runtime()) }); err != nil {
		t.Fatal(err)
	}
	return rg
}

func (f *environmentFixture) acquire(t *testing.T, holder string) (heldLease, bool) {
	t.Helper()
	l, ok, err := f.leases.TryAcquire(t.Context(), executionenvironment.LeaseName(f.id), holder, leaseTTL)
	if err != nil {
		t.Fatal(err)
	}
	return heldLease{l}, ok
}

func (f *environmentFixture) report(at time.Time) agent.Report {
	return agent.Report{
		Name: executionenvironment.ClusterAgentName(f.name, "node-1"), ObservedAt: at, Status: agent.StatusAlive,
		Architecture: "x86_64", Version: "k8s",
	}
}

func (f *environmentFixture) write(l heldLease) agent.EnvironmentWrite {
	return agent.EnvironmentWrite{Environment: f.id, Lease: l.Lease, ResourceGroup: &f.group}
}

func TestOneOfTwoWorkersHoldsTheLeaseOfAnEnvironmentAndItsWriteSetsTheEnvironment(t *testing.T) {
	f := newEnvironment(t)
	first, ok := f.acquire(t, "worker-1")
	if !ok {
		t.Fatal("the first worker did not get the lease")
	}
	if _, ok := f.acquire(t, "worker-2"); ok {
		t.Fatal("two workers hold the lease of the environment")
	}
	res, err := f.agents.ReportFromEnvironment(t.Context(), f.write(first), f.report(time.Now()))
	if err != nil || !res.Registered || !res.Applied {
		t.Fatalf("ReportFromEnvironment = %+v, %v", res, err)
	}
	var env, group uuid.UUID
	if err := f.pool.QueryRow(t.Context(), `SELECT execution_environment_id, resource_group_id FROM agents WHERE name = $1`, f.report(time.Now()).Name).Scan(&env, &group); err != nil {
		t.Fatal(err)
	}
	var id uuid.UUID
	if err := f.pool.QueryRow(t.Context(), `SELECT id FROM agents`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if res.AgentID.UUID() != id || res.ResourceGroupID != f.group {
		t.Fatalf("result = %+v, want the agent %s and the group %s", res, id, f.group)
	}
	if env != f.id.UUID() || group != f.group.UUID() {
		t.Fatalf("agent environment = %s, group = %s, want %s and %s", env, group, f.id.UUID(), f.group.UUID())
	}
}

func TestAWriteUnderAnOlderTermIsRejected(t *testing.T) {
	f := newEnvironment(t)
	old, _ := f.acquire(t, "worker-1")
	if _, err := f.pool.Exec(t.Context(), `UPDATE leases SET expires_at = now() - interval '1 second' WHERE name = $1`, old.Name); err != nil {
		t.Fatal(err)
	}
	current, ok := f.acquire(t, "worker-2")
	if !ok || current.Term <= old.Term {
		t.Fatalf("second lease = %+v, %v, want a higher term than %d", current, ok, old.Term)
	}
	_, err := f.agents.ReportFromEnvironment(t.Context(), f.write(old), f.report(time.Now()))
	if !errors.Is(err, errcode.Conflict) {
		t.Fatalf("a write under the old term = %v, want Conflict", err)
	}
	var n int
	if err := f.pool.QueryRow(t.Context(), `SELECT count(*) FROM agents`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("agents after the rejected write = %d, %v, want 0", n, err)
	}
	if _, err := f.agents.ReportFromEnvironment(t.Context(), f.write(current), f.report(time.Now())); err != nil {
		t.Fatalf("a write under the current term = %v", err)
	}
}

func TestAReportOlderThanTheStoredObservationChangesNothing(t *testing.T) {
	f := newEnvironment(t)
	l, _ := f.acquire(t, "worker-1")
	now := time.Now()
	if _, err := f.agents.ReportFromEnvironment(t.Context(), f.write(l), f.report(now)); err != nil {
		t.Fatal(err)
	}
	res, err := f.agents.ReportFromEnvironment(t.Context(), f.write(l), f.report(now.Add(-time.Minute)))
	if err != nil || res.Applied {
		t.Fatalf("an older report = %+v, %v, want not applied", res, err)
	}
}

func TestAChangedResourceGroupOfTheEnvironmentMovesItsAgents(t *testing.T) {
	f := newEnvironment(t)
	l, _ := f.acquire(t, "worker-1")
	now := time.Now()
	if _, err := f.agents.ReportFromEnvironment(t.Context(), f.write(l), f.report(now)); err != nil {
		t.Fatal(err)
	}
	other := f.resourceGroup(t, "other", false)
	f.join(t, other)
	w := f.write(l)
	w.ResourceGroup = &other
	res, err := f.agents.ReportFromEnvironment(t.Context(), w, f.report(now.Add(time.Second)))
	if err != nil || res.ResourceGroupID != other {
		t.Fatalf("ReportFromEnvironment = %+v, %v, want the group %s", res, err, other)
	}
	var group uuid.UUID
	if err := f.pool.QueryRow(t.Context(), `SELECT resource_group_id FROM agents WHERE name = $1`, f.report(now).Name).Scan(&group); err != nil {
		t.Fatal(err)
	}
	if group != other.UUID() {
		t.Fatalf("agent group = %s, want %s", group, other.UUID())
	}
}

func TestAnEnvironmentWithoutAResourceGroupMakesNoAgentAndKeepsTheKnownOnes(t *testing.T) {
	f := newEnvironment(t)
	l, _ := f.acquire(t, "worker-1")
	now := time.Now()
	w := f.write(l)
	w.ResourceGroup = nil
	res, err := f.agents.ReportFromEnvironment(t.Context(), w, f.report(now))
	if err != nil || res.Registered || res.Applied {
		t.Fatalf("a new node = %+v, %v, want nothing", res, err)
	}
	if got := f.agentsByNode(t); len(got) != 0 {
		t.Fatalf("agents = %v, want none", got)
	}
	if _, err := f.agents.ReportFromEnvironment(t.Context(), f.write(l), f.report(now)); err != nil {
		t.Fatal(err)
	}
	res, err = f.agents.ReportFromEnvironment(t.Context(), w, f.report(now.Add(time.Second)))
	if err != nil || !res.Applied {
		t.Fatalf("a known node = %+v, %v, want applied", res, err)
	}
	want := map[string]string{"cluster-a_node-1": "k8s -"}
	if got := f.agentsByNode(t); !maps.Equal(got, want) {
		t.Fatalf("agents = %v, want %v", got, want)
	}
}

// An agent that runs a kernel of an unfinished session stays in its group while the rest of its
// report is stored, and moves at a report after the kernel ended. A designation does not hold it.
func TestAnAgentOfAnUnfinishedSessionDoesNotMove(t *testing.T) {
	f := newEnvironment(t)
	l, _ := f.acquire(t, "worker-1")
	now := time.Now()
	if _, err := f.agents.ReportFromEnvironment(t.Context(), f.write(l), f.report(now)); err != nil {
		t.Fatal(err)
	}
	other := f.resourceGroup(t, "other", false)
	f.join(t, other)
	w := f.write(l)
	w.ResourceGroup = &other
	var agentID uuid.UUID
	if err := f.pool.QueryRow(t.Context(), `SELECT id FROM agents`).Scan(&agentID); err != nil {
		t.Fatal(err)
	}
	f.hold(t, agentID)
	send := func(at time.Time) (uuid.UUID, string) {
		t.Helper()
		r := f.report(at)
		r.Version = "v2"
		res, err := f.agents.ReportFromEnvironment(t.Context(), w, r)
		if err != nil || !res.Applied {
			t.Fatalf("ReportFromEnvironment = %+v, %v", res, err)
		}
		var got uuid.UUID
		var version string
		if err := f.pool.QueryRow(t.Context(), `SELECT resource_group_id, version FROM agents WHERE id = $1`, agentID).Scan(&got, &version); err != nil {
			t.Fatal(err)
		}
		if res.AgentID.UUID() != agentID || res.ResourceGroupID.UUID() != got {
			t.Fatalf("result = %+v, want the agent %s and the stored group %s", res, agentID, got)
		}
		return got, version
	}
	if got, version := send(now.Add(time.Second)); got != f.group.UUID() || version != "v2" {
		t.Fatalf("agent of an unfinished session: group = %s, version = %s, want %s and v2", got, version, f.group.UUID())
	}
	// The designation stays: only the kernel of the session ended.
	if _, err := f.pool.Exec(t.Context(), `UPDATE kernels SET state = 'terminated', terminated_at = now()`); err != nil {
		t.Fatal(err)
	}
	if got, _ := send(now.Add(2 * time.Second)); got != other.UUID() {
		t.Fatalf("agent with no kernel: group = %s, want %s", got, other.UUID())
	}
}

func TestTheResultOfAReportHasWhetherTheAgentTakesNewWork(t *testing.T) {
	f := newEnvironment(t)
	l, _ := f.acquire(t, "worker-1")
	now := time.Now()
	for i, schedulable := range []bool{true, false, true} {
		if _, err := f.pool.Exec(t.Context(), `UPDATE agents SET schedulable = $1`, schedulable); err != nil {
			t.Fatal(err)
		}
		res, err := f.agents.ReportFromEnvironment(t.Context(), f.write(l), f.report(now.Add(time.Duration(i)*time.Second)))
		if err != nil {
			t.Fatal(err)
		}
		// The first report registers the agent, after the update.
		if res.Schedulable != schedulable {
			t.Fatalf("report %d: schedulable = %t, want %t", i, res.Schedulable, schedulable)
		}
	}
}

// label gives the environment a node label key and each group a value it selects.
func (f *environmentFixture) label(t *testing.T, values map[entity.ResourceGroupID]string) {
	t.Helper()
	err := pgx.BeginFunc(t.Context(), f.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `UPDATE execution_environments SET node_label_key = 'pool' WHERE id = $1`, f.id.UUID()); err != nil {
			return err
		}
		for group, value := range values {
			err := groupcluster.New().Set(t.Context(), tx, groupcluster.Selection{Group: group, Cluster: f.id, Values: []string{value}}, errcode.Update)
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// labeledNode is a node with the value of its label, observed at a time.
type labeledNode struct {
	name, value string
	at          time.Time
}

// node reports the node.
func (f *environmentFixture) node(t *testing.T, l heldLease, n labeledNode) agent.ReportResult {
	t.Helper()
	r := f.report(n.at)
	r.Name, r.NodeLabelValue = executionenvironment.ClusterAgentName(f.name, n.name), &n.value
	res, err := f.agents.ReportFromEnvironment(t.Context(), f.write(l), r)
	if err != nil {
		t.Fatalf("report of %s with %q: %v", n.name, n.value, err)
	}
	return res
}

// agentsByNode is the resource group and the node label value of each agent.
func (f *environmentFixture) agentsByNode(t *testing.T) map[string]string {
	t.Helper()
	rows, err := f.pool.Query(t.Context(), `SELECT a.name, g.name || ' ' || COALESCE(a.node_label_value, '-')
		FROM agents a JOIN resource_groups g ON g.id = a.resource_group_id`)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	var name, got string
	if _, err := pgx.ForEachRow(rows, []any{&name, &got}, func() error { out[name] = got; return nil }); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestANodeJoinsTheGroupThatSelectsItsLabelValue(t *testing.T) {
	f := newEnvironment(t)
	other := f.resourceGroup(t, "other", false)
	f.label(t, map[entity.ResourceGroupID]string{f.group: "a", other: "b"})
	l, _ := f.acquire(t, "worker-1")
	now := time.Now()
	f.node(t, l, labeledNode{"node-1", "a", now})
	f.node(t, l, labeledNode{"node-2", "b", now})
	if res := f.node(t, l, labeledNode{"node-3", "c", now}); res.Registered || res.Applied {
		t.Errorf("a new node with a value no group selects = %+v, want nothing", res)
	}
	want := map[string]string{"cluster-a_node-1": "k8s a", "cluster-a_node-2": "other b"}
	if got := f.agentsByNode(t); !maps.Equal(got, want) {
		t.Fatalf("agents = %v, want %v", got, want)
	}
}

func TestAChangedLabelMovesTheAgentAfterItsSessionsEnd(t *testing.T) {
	f := newEnvironment(t)
	other := f.resourceGroup(t, "other", false)
	f.label(t, map[entity.ResourceGroupID]string{f.group: "a", other: "b"})
	l, _ := f.acquire(t, "worker-1")
	now := time.Now()
	f.node(t, l, labeledNode{"node-1", "a", now})
	var agentID uuid.UUID
	if err := f.pool.QueryRow(t.Context(), `SELECT id FROM agents`).Scan(&agentID); err != nil {
		t.Fatal(err)
	}
	f.hold(t, agentID)
	check := func(value, want string, after time.Duration) {
		t.Helper()
		f.node(t, l, labeledNode{"node-1", value, now.Add(after)})
		if got := f.agentsByNode(t)["cluster-a_node-1"]; got != want {
			t.Fatalf("after %q: agent = %q, want %q", value, got, want)
		}
	}
	check("b", "k8s b", time.Second)
	if _, err := f.pool.Exec(t.Context(), `UPDATE kernels SET state = 'terminated', terminated_at = now()`); err != nil {
		t.Fatal(err)
	}
	check("b", "other b", 2*time.Second)
	check("c", "other c", 3*time.Second)
}

// An agent that runs a replica without a session stays in its group when its label changes, and
// moves at a report after the replica ended.
func TestAChangedLabelMovesTheAgentAfterItsReplicasEnd(t *testing.T) {
	f := newEnvironment(t)
	other := f.resourceGroup(t, "other", false)
	f.label(t, map[entity.ResourceGroupID]string{f.group: "a", other: "b"})
	l, _ := f.acquire(t, "worker-1")
	now := time.Now()
	f.node(t, l, labeledNode{"node-1", "a", now})
	var agentID uuid.UUID
	if err := f.pool.QueryRow(t.Context(), `SELECT id FROM agents`).Scan(&agentID); err != nil {
		t.Fatal(err)
	}
	err := pgx.BeginFunc(t.Context(), f.pool, func(tx pgx.Tx) error {
		// The replica names a deployment and a group that are not rows of the database.
		if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), `INSERT INTO replicas (deployment_id, replica_group_id, state, state_changed_at, traffic, runtime_id, agent_id)
			VALUES (gen_random_uuid(), gen_random_uuid(), 'running', now(), 'active', 'pod', $1)`, agentID)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	check := func(want string, after time.Duration) {
		t.Helper()
		f.node(t, l, labeledNode{"node-1", "b", now.Add(after)})
		if got := f.agentsByNode(t)["cluster-a_node-1"]; got != want {
			t.Fatalf("agent = %q, want %q", got, want)
		}
	}
	check("k8s b", time.Second)
	if _, err := f.pool.Exec(t.Context(), `UPDATE replicas SET state = 'terminated', traffic = 'inactive', terminated_at = now()`); err != nil {
		t.Fatal(err)
	}
	check("other b", 2*time.Second)
}

// hold runs a kernel of an unfinished session of the group of the fixture on the agent, which the
// session designates.
func (f *environmentFixture) hold(t *testing.T, agentID uuid.UUID) {
	t.Helper()
	session, group := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	args := pgx.NamedArgs{"session": session, "group": group, "agent": agentID, "rg": f.group.UUID()}
	err := pgx.BeginFunc(t.Context(), f.pool, func(tx pgx.Tx) error {
		for _, sql := range []string{
			`SET LOCAL session_replication_role = replica`,
			`INSERT INTO sessions (id, name, session_type, tier, cluster_size, resource_group_id, project_id, state, agent_selection_policy, handler_options, desired_state, state_changed_at, updated_at)
				VALUES (@session, 'held', 'interactive', 0, 1, @rg, gen_random_uuid(), 'running', 'strict', '{}', 'running', now(), now())`,
			`INSERT INTO session_agent_relations (session_id, agent_id) VALUES (@session, @agent)`,
			`INSERT INTO kernel_groups (id, session_id, role, replica_count) VALUES (@group, @session, 'main', 1)`,
			`INSERT INTO kernels (session_id, kernel_group_id, agent_id, cluster_idx, local_rank, cluster_hostname, state, state_changed_at, updated_at)
				VALUES (@session, @group, @agent, 1, 0, 'main1', 'running', now(), now())`,
		} {
			if _, err := tx.Exec(t.Context(), sql, args); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestTheDirectoryMapsAnAgentToItsNodeInsideItsEnvironmentOnly(t *testing.T) {
	f := newEnvironment(t)
	l, _ := f.acquire(t, "worker-1")
	rep := f.report(time.Now())
	if _, err := f.agents.ReportFromEnvironment(t.Context(), f.write(l), rep); err != nil {
		t.Fatal(err)
	}
	id, ok, err := f.agents.AgentID(t.Context(), f.id, "node-1")
	if err != nil || !ok {
		t.Fatalf("AgentID = %v, %v, %v", id, ok, err)
	}
	node, ok, err := f.agents.NodeName(t.Context(), f.id, id)
	if err != nil || !ok || node != "node-1" {
		t.Fatalf("NodeName = %q, %v, %v, want node-1", node, ok, err)
	}
	if _, ok, err := f.agents.AgentID(t.Context(), f.id, "node-2"); err != nil || ok {
		t.Fatalf("AgentID of a node no agent has = %v, %v", ok, err)
	}
	other := entity.NewID[entity.ExecutionEnvironmentKind](uuid.Must(uuid.NewV7()))
	if _, ok, err := f.agents.NodeName(t.Context(), other, id); err != nil || ok {
		t.Fatalf("NodeName in another environment = %v, %v, want false", ok, err)
	}
}
