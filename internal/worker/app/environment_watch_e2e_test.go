package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/reconcile"
	"github.com/lablup/backend.ai/internal/routine"
	"github.com/lablup/backend.ai/internal/runtime/fake"
	workeragent "github.com/lablup/backend.ai/internal/store/worker/agent"
	leasestore "github.com/lablup/backend.ai/internal/store/worker/lease"
	"github.com/lablup/backend.ai/internal/worker/environment"
)

// clusterCache is an environment of a cluster that is synced while its watch runs on this
// server, as the cache of a Kubernetes runtime is.
type clusterCache struct {
	*environment.FakeEnvironment
}

func (c clusterCache) Routine() routine.Routine { return clusterCacheWatch(c) }

type clusterCacheWatch struct {
	*environment.FakeEnvironment
}

func (clusterCacheWatch) Name() string { return "cluster cache watch" }

func (w clusterCacheWatch) Run(ctx context.Context) error {
	w.SetSynced(true)
	defer w.SetSynced(false)
	<-ctx.Done()
	return nil
}

// clusterFactory builds the cache of one server. The servers share the cluster.
type clusterFactory struct{ kernels *fake.Kernels }

func (clusterFactory) Kind() executionenvironment.Kind { return executionenvironment.KindFake }

func (f clusterFactory) Build(_ context.Context, reg executionenvironment.Registration) (environment.Environment, error) {
	e := environment.NewFakeEnvironment(reg.Name)
	e.Kernel = f.kernels
	e.SetSynced(false)
	return clusterCache{e}, nil
}

type noChanges struct{}

func (noChanges) Changed(executionenvironment.Change)    {}
func (noChanges) Resynced(entity.ExecutionEnvironmentID) {}

// serverRegistry is the registry of one server with the environment registered.
func serverRegistry(t *testing.T, f clusterFactory, reg executionenvironment.Registration) *environment.Registry {
	t.Helper()
	r, err := environment.NewRegistry(environment.Options{Concurrency: 4}, nil, f)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Sync(t.Context(), []executionenvironment.Registration{reg}); err != nil {
		t.Fatal(err)
	}
	return r
}

// One server holds the lease of the environment and another runs the Machines of the session and
// the kernel: the second reads the cluster with its own watch, so the session runs and ends.
func TestASessionRunsWhenAnotherServerHoldsTheLeaseOfTheEnvironment(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	var id uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO execution_environments (name, kind) VALUES ('env', 'fake') RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	e.AddAgent(agentAID(), e.GroupA, 8)
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE agents SET execution_environment_id = @env WHERE id = @id`, pgx.NamedArgs{"env": id, "id": agentAID()})
	})
	session, _ := e.AddSession(e.GroupA, "split")
	envID := entity.NewID[entity.ExecutionEnvironmentKind](id)
	group := entity.NewID[entity.ResourceGroupKind](e.GroupA)
	registration := executionenvironment.Registration{
		ExecutionEnvironment: executionenvironment.ExecutionEnvironment{ID: envID, Name: "env", Kind: executionenvironment.KindFake},
		ClusterGroupID:       &group,
	}
	factory := clusterFactory{kernels: fake.NewKernels()}

	// The first server: the lease of the environment and its node report.
	holder := serverRegistry(t, factory, registration)
	agents, err := workeragent.New(e.pool)
	if err != nil {
		t.Fatal(err)
	}
	nodes, err := environment.NewNodeReport(holder, agents, reconcile.SystemClock{},
		environment.NodeOptions{Interval: time.Second, LabelTimeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	g, ctx := routine.NewGroup(t.Context())
	t.Cleanup(func() {
		g.Stop()
		if err := g.Wait(); err != nil {
			t.Error(err)
		}
	})
	leases, err := leasestore.New(e.pool)
	if err != nil {
		t.Fatal(err)
	}
	lease, ok, err := leases.TryAcquire(ctx, executionenvironment.LeaseName(envID), "holder", time.Hour)
	if err != nil || !ok {
		t.Fatalf("acquire the lease of the environment: %v, %v", ok, err)
	}
	g.Go(nodes.Job(worker.Lease{Name: lease.Name, Holder: lease.Holder, Term: lease.Term}))

	// The second server: the Machines, and the watches it runs with no lease.
	other := serverRegistry(t, factory, registration)
	watches, err := environment.NewWatches(other, noChanges{}, reconcile.SystemClock{}, environment.WatchesOptions{
		Interval: 10 * time.Millisecond, RetryBase: time.Second, RetryMax: time.Second, StopTimeout: time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	g.Go(watches)
	e.start(environment.NewSessionRouter(other))

	e.waitState(session, "running")
	e.setDesired(session, "terminated", false)
	e.waitState(session, "terminated")
}
