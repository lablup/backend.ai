package workeragent_test

import (
	"errors"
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
	if err := pool.QueryRow(t.Context(), `INSERT INTO execution_environments (name, kind, resource_group_id) VALUES ('cluster-a', 'fake', $1) RETURNING id`, f.group.UUID()).Scan(&envID); err != nil {
		t.Fatal(err)
	}
	f.id = entity.NewID[entity.ExecutionEnvironmentKind](envID)
	return f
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
	return agent.EnvironmentWrite{Environment: f.id, Lease: l.Lease, ResourceGroup: f.group}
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
	w := f.write(l)
	w.ResourceGroup = other
	if _, err := f.agents.ReportFromEnvironment(t.Context(), w, f.report(now.Add(time.Second))); err != nil {
		t.Fatal(err)
	}
	var group uuid.UUID
	if err := f.pool.QueryRow(t.Context(), `SELECT resource_group_id FROM agents WHERE name = $1`, f.report(now).Name).Scan(&group); err != nil {
		t.Fatal(err)
	}
	if group != other.UUID() {
		t.Fatalf("agent group = %s, want %s", group, other.UUID())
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
