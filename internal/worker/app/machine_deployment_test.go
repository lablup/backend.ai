package app_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/metricpreset"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/reconcile"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
	workerdeployment "github.com/lablup/backend.ai/internal/store/worker/deployment"
	deploymentmachine "github.com/lablup/backend.ai/internal/worker/machines/deployment"
	replicamachine "github.com/lablup/backend.ai/internal/worker/machines/replica"
	replicagroupmachine "github.com/lablup/backend.ai/internal/worker/machines/replicagroup"
)

type noLeases struct{}

func (noLeases) TryAcquire(context.Context, string, string, time.Duration) (worker.Lease, bool, error) {
	return worker.Lease{}, false, nil
}

func (noLeases) Renew(context.Context, worker.Lease, time.Duration) (bool, error) { return false, nil }

func (noLeases) Release(context.Context, worker.Lease) error { return nil }

type noFailures struct{}

func (noFailures) RecordFailures(context.Context, []worker.FailureRecord) error { return nil }

type noSessions struct{}

func (noSessions) Create(context.Context, pgx.Tx, deployment.ReplicaSession) (deployment.SessionResult, error) {
	return deployment.SessionResult{}, nil
}

func (noSessions) Terminate(context.Context, pgx.Tx, []entity.SessionID, bool) error { return nil }

type noMetrics struct{}

func (noMetrics) Value(context.Context, metricpreset.MetricPreset, entity.DeploymentID) deployment.MetricReading {
	return deployment.MetricReading{}
}

type noRoutes struct{}

func (noRoutes) Put(context.Context, deployment.Route) (string, error) { return "", nil }

func (noRoutes) Delete(context.Context, entity.DeploymentID) error { return nil }

func TestTheThreeMachinesOfADeploymentRegister(t *testing.T) {
	registerDeployment(t, workerdeployment.Collaborators{Sessions: noSessions{}})
}

func TestTheMachinesRegisterWithTheMetricsAndTheRoutes(t *testing.T) {
	registerDeployment(t, workerdeployment.Collaborators{Sessions: noSessions{}, Metrics: noMetrics{}, Routes: noRoutes{}})
}

// registerDeployment registers the Machines on a store whose pool never connects: the
// registration checks the Steps and the Actions, and reads no row.
func registerDeployment(t *testing.T, collab workerdeployment.Collaborators) {
	t.Helper()
	pool, err := pgxpool.New(t.Context(), "postgres://nobody@127.0.0.1:1/none")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	wake, err := wakeup.New(pool, wakeup.Options{})
	if err != nil {
		t.Fatal(err)
	}
	store, err := workerdeployment.New(pool, wake, collab)
	if err != nil {
		t.Fatal(err)
	}
	deployments, err := deploymentmachine.New(store)
	if err != nil {
		t.Fatal(err)
	}
	groups, err := replicagroupmachine.New(store)
	if err != nil {
		t.Fatal(err)
	}
	replicas, err := replicamachine.New(store, nil)
	if err != nil {
		t.Fatal(err)
	}
	w, err := reconcile.NewWorker(reconcile.Config{Holder: "w", LeaseTTL: time.Second},
		reconcile.Deps{Leases: noLeases{}, Notifications: make(chan worker.Notification), Failures: noFailures{}, Clock: reconcile.SystemClock{}})
	if err != nil {
		t.Fatal(err)
	}
	opts := reconcile.Options{Workers: 1, Batch: 1, Backoff: reconcile.Backoff{Base: time.Second, Max: time.Minute}, PollInterval: time.Second, ScanGap: time.Second}
	if err := reconcile.Register(w, deployments, opts); err != nil {
		t.Fatalf("register the deployment: %v", err)
	}
	if err := reconcile.Register(w, groups, opts); err != nil {
		t.Fatalf("register the replica group: %v", err)
	}
	if err := reconcile.Register(w, replicas, opts); err != nil {
		t.Fatalf("register the replica: %v", err)
	}
	want := []entity.Type{"deployment", "replica", "replica_group"}
	if got := slices.Sorted(slices.Values(w.Types())); !slices.Equal(got, want) {
		t.Fatalf("registered %v, want %v", got, want)
	}
}
