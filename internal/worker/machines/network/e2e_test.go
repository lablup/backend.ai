package networkmachine_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/reconcile"
	"github.com/lablup/backend.ai/internal/runtime/fake"
	workerhistory "github.com/lablup/backend.ai/internal/store/worker/history"
	leasestore "github.com/lablup/backend.ai/internal/store/worker/lease"
	workernetwork "github.com/lablup/backend.ai/internal/store/worker/network"
	networkmachine "github.com/lablup/backend.ai/internal/worker/machines/network"
)

const (
	waitFor    = 30 * time.Second
	checkEvery = 50 * time.Millisecond
	stopWithin = 10 * time.Second
)

// running is a started worker.
type running struct {
	cancel context.CancelFunc
	done   chan struct{}
}

func (r *running) stop(t *testing.T) {
	t.Helper()
	defer r.cancel()
	r.cancel()
	select {
	case <-r.done:
	case <-time.After(stopWithin):
		t.Error("the worker did not stop")
	}
}

func start(t *testing.T, pool *pgxpool.Pool, rt networkmachine.Runtime) {
	t.Helper()
	leases, err := leasestore.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	failures, err := workerhistory.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	notes := make(chan worker.Notification, 1)
	notes <- worker.Notification{Connected: true}
	w, err := reconcile.NewWorker(
		reconcile.Config{Holder: "e2e-" + uuid.Must(uuid.NewV7()).String(), LeaseTTL: 5 * time.Second},
		reconcile.Deps{Leases: leases, Notifications: notes, Failures: failures, Clock: reconcile.SystemClock{}},
	)
	if err != nil {
		t.Fatal(err)
	}
	store, err := workernetwork.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	m, err := networkmachine.New(store, rt, networkmachine.Options{})
	if err != nil {
		t.Fatal(err)
	}
	opts := reconcile.Options{
		Workers: 1, Batch: 50, Backoff: reconcile.Backoff{Base: 50 * time.Millisecond, Max: 200 * time.Millisecond},
		PollInterval: 150 * time.Millisecond, ScanGap: 20 * time.Millisecond,
	}
	if err := reconcile.Register(w, m, opts); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(requestctx.WithActor(t.Context(), requestctx.WorkerActor()))
	r := &running{cancel: cancel, done: make(chan struct{})}
	go func() {
		defer close(r.done)
		_ = w.Run(ctx)
	}()
	t.Cleanup(func() { r.stop(t) })
}

func addNetwork(t *testing.T, pool *pgxpool.Pool, state string, desired *string) uuid.UUID {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	err := dbtest.InTx(t, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), `INSERT INTO networks (id, name, driver, project_id, state, desired_state, state_changed_at)
			VALUES ($1, $2, 'bridge', $3, $4, $5, now())`, id, "net-"+id.String(), uuid.Must(uuid.NewV7()), state, desired)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(waitFor)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(checkEvery)
	}
}

func stateOf(t *testing.T, pool *pgxpool.Pool, id uuid.UUID) string {
	t.Helper()
	var s string
	err := pool.QueryRow(t.Context(), `SELECT state FROM networks WHERE id = $1`, id).Scan(&s)
	if err != nil {
		return ""
	}
	return s
}

// A creating network is created on the runtime and becomes ready, once.
func TestACreatingNetworkBecomesReady(t *testing.T) {
	pool := dbtest.New(t)
	id := addNetwork(t, pool, "creating", nil)
	rt := fake.NewTargetedNetworks()
	start(t, pool, rt)
	waitUntil(t, "the network to be ready", func() bool { return stateOf(t, pool, id) == "ready" })
}

// A network the runtime rejects fails with the reason of the runtime.
func TestARejectedNetworkFails(t *testing.T) {
	pool := dbtest.New(t)
	id := addNetwork(t, pool, "creating", nil)
	rt := fake.NewTargetedNetworks()
	rt.Reject(id.String(), "driver_unknown", "no such driver")
	start(t, pool, rt)
	waitUntil(t, "the network to fail", func() bool { return stateOf(t, pool, id) == "failed" })
	var code string
	err := pool.QueryRow(t.Context(), `SELECT error_code FROM transition_history
		WHERE target_type = 'network' AND target_id = $1 AND to_state = 'failed'`, id).Scan(&code)
	if err != nil || code != "driver_unknown" {
		t.Fatalf("error code = %q, %v, want driver_unknown", code, err)
	}
}

// A network whose purge is requested is deleted from the runtime and then from the table, but
// not while an unfinished session names it: it stays ready until the session ends.
func TestAPurgedNetworkWaitsForItsSessions(t *testing.T) {
	pool := dbtest.New(t)
	purged := "purged"
	id := addNetwork(t, pool, "ready", &purged)
	session := uuid.Must(uuid.NewV7())
	err := dbtest.InTx(t, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), `INSERT INTO sessions (id, name, session_type, tier, cluster_size, resource_group_id, project_id, network_id, state, agent_selection_policy, handler_options, desired_state, state_changed_at, updated_at)
			VALUES ($1, 'named', 'interactive', 0, 1, $2, $2, $3, 'running', 'strict', '{}', 'running', now(), now())`, session, uuid.Must(uuid.NewV7()), id)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	rt := fake.NewTargetedNetworks()
	start(t, pool, rt)
	time.Sleep(10 * checkEvery)
	if got := stateOf(t, pool, id); got != "ready" {
		t.Fatalf("state with a session naming it = %q, want ready", got)
	}
	if _, err := pool.Exec(t.Context(), `UPDATE sessions SET state = 'terminated', terminated_at = now() WHERE id = $1`, session); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "the network to be deleted", func() bool { return stateOf(t, pool, id) == "" })
}
