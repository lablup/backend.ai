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

const (
	leaseTTL = time.Minute
	group    = "k8s"
)

// heldLease is a lease a worker holds.
type heldLease struct{ worker.Lease }

type environmentFixture struct {
	pool   *pgxpool.Pool
	agents *workeragent.Store
	leases *leasestore.Store
	id     entity.ExecutionEnvironmentID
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
	var profile, groupID, envID uuid.UUID
	if err := pool.QueryRow(t.Context(), `INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES ('sp', 'fifo', '{}') RETURNING id`).Scan(&profile); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(t.Context(), `INSERT INTO resource_groups (name, is_default, scheduling_profile_id) VALUES ($1, true, $2) RETURNING id`, group, profile).Scan(&groupID); err != nil {
		t.Fatal(err)
	}
	rg := entity.NewID[entity.ResourceGroupKind](groupID)
	if err := pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error { return graph.New().ProvisionGlobal(t.Context(), tx, rg.Runtime()) }); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(t.Context(), `INSERT INTO execution_environments (name, kind, resource_group_id) VALUES ('cluster-a', 'fake', $1) RETURNING id`, groupID).Scan(&envID); err != nil {
		t.Fatal(err)
	}
	return &environmentFixture{pool: pool, agents: agents, leases: leases, id: entity.NewID[entity.ExecutionEnvironmentKind](envID), name: "cluster-a"}
}

func (f *environmentFixture) acquire(t *testing.T, holder string) (heldLease, bool) {
	t.Helper()
	l, ok, err := f.leases.TryAcquire(t.Context(), executionenvironment.LeaseName(f.id), holder, leaseTTL)
	if err != nil {
		t.Fatal(err)
	}
	return heldLease{l}, ok
}

func (f *environmentFixture) report(version string) agent.Report {
	return agent.Report{
		Name: executionenvironment.ClusterAgentName(f.name, "node-1"), ObservedAt: time.Now(), Status: agent.StatusAlive,
		ResourceGroup: group, Architecture: "x86_64", Version: "k8s", ResourceVersion: version,
	}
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
	res, err := f.agents.ReportFromEnvironment(t.Context(), agent.EnvironmentWrite{Environment: f.id, Lease: first.Lease}, f.report("10"))
	if err != nil || !res.Registered || !res.Applied {
		t.Fatalf("ReportFromEnvironment = %+v, %v", res, err)
	}
	var env uuid.UUID
	var version string
	if err := f.pool.QueryRow(t.Context(), `SELECT execution_environment_id, resource_version FROM agents WHERE name = $1`, f.report("").Name).Scan(&env, &version); err != nil {
		t.Fatal(err)
	}
	if env != f.id.UUID() || version != "10" {
		t.Fatalf("agent environment = %s, resourceVersion = %q, want %s and 10", env, version, f.id.UUID())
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
	_, err := f.agents.ReportFromEnvironment(t.Context(), agent.EnvironmentWrite{Environment: f.id, Lease: old.Lease}, f.report("10"))
	if !errors.Is(err, errcode.Conflict) {
		t.Fatalf("a write under the old term = %v, want Conflict", err)
	}
	var n int
	if err := f.pool.QueryRow(t.Context(), `SELECT count(*) FROM agents`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("agents after the rejected write = %d, %v, want 0", n, err)
	}
	if _, err := f.agents.ReportFromEnvironment(t.Context(), agent.EnvironmentWrite{Environment: f.id, Lease: current.Lease}, f.report("10")); err != nil {
		t.Fatalf("a write under the current term = %v", err)
	}
}

func TestAWriteThatExpectsAnotherResourceVersionIsRejected(t *testing.T) {
	f := newEnvironment(t)
	l, _ := f.acquire(t, "worker-1")
	w := agent.EnvironmentWrite{Environment: f.id, Lease: l.Lease}
	if _, err := f.agents.ReportFromEnvironment(t.Context(), w, f.report("10")); err != nil {
		t.Fatal(err)
	}
	stale, current := "9", "10"
	w.Expected = &stale
	if _, err := f.agents.ReportFromEnvironment(t.Context(), w, f.report("11")); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("a write that expects 9 over 10 = %v, want Conflict", err)
	}
	w.Expected = &current
	if _, err := f.agents.ReportFromEnvironment(t.Context(), w, f.report("11")); err != nil {
		t.Fatalf("a write that expects 10 over 10 = %v", err)
	}
}
