package agentstore_test

import (
	"context"
	"net/netip"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	agentstore "github.com/lablup/backend.ai/internal/store/api/agent"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/worker/agent/agentstoretest"
)

type dropAudit struct{}

func (dropAudit) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

type dropWake struct{}

func (dropWake) Notify(entity.Type) {}

type env struct {
	pool  *pgxpool.Pool
	store *agentstore.Store
	// reporter stores the reports of the agents.
	reporter agentstoretest.Reporter
	admin    context.Context
	user     context.Context
	group    entity.ResourceGroupID
}

func userCtx(role rbac.SystemRole) context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	user := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	u := requestctx.ActorUser{ID: user, Role: role}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

// buildStore builds the store on the pool; a nil pool is a store that only declares.
func buildStore(t *testing.T, pool *pgxpool.Pool, singletons rbacstore.Singletons) *agentstore.Store {
	t.Helper()
	return buildStoreWithAudit(t, pool, singletons, dropAudit{})
}

// buildStoreWithAudit is buildStore with the recorder.
func buildStoreWithAudit(t *testing.T, pool *pgxpool.Pool, singletons rbacstore.Singletons, recorder audit.Recorder) *agentstore.Store {
	t.Helper()
	store, err := agentstore.New(agentstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: recorder, Positions: writepos.New()},
		Graph:    graph.New(),
		History:  history.New(),
		Wakeup:   dropWake{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return store
}

// newEnv builds the store on a test database with a default resource group and the slot types
// cpu and mem; the test is skipped under -short.
func newEnv(t *testing.T) *env {
	t.Helper()
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	store := buildStore(t, pool, singletons)
	e := &env{pool: pool, store: store, reporter: agentstoretest.New(t, pool), admin: userCtx(rbac.Superadmin), user: userCtx(rbac.User)}
	for _, name := range []string{"cpu", "mem"} {
		if _, err := pool.Exec(t.Context(), `INSERT INTO resource_slot_types (slot_name, slot_type) VALUES ($1, 'count') ON CONFLICT DO NOTHING`, name); err != nil {
			t.Fatal(err)
		}
	}
	e.group = e.resourceGroup(t, "default", true)
	return e
}

// resourceGroup inserts a resource group with its permission graph node.
func (e *env) resourceGroup(t *testing.T, name string, isDefault bool) entity.ResourceGroupID {
	t.Helper()
	var profile, id uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES ($1, 'fifo', '{}') RETURNING id`, "sp-"+name).Scan(&profile); err != nil {
		t.Fatal(err)
	}
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO resource_groups (name, is_default, scheduling_profile_id) VALUES ($1, $2, $3) RETURNING id`, name, isDefault, profile).Scan(&id); err != nil {
		t.Fatal(err)
	}
	rg := entity.NewID[entity.ResourceGroupKind](id)
	err := pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error { return graph.New().ProvisionGlobal(t.Context(), tx, rg.Runtime()) })
	if err != nil {
		t.Fatal(err)
	}
	return rg
}

// raced are the errors of the two transactions of race.
type raced struct{ first, second error }

// race runs first and then second while first holds its transaction open: a trigger on the
// statement `after` of first waits for an advisory lock of the test. second ends or waits for a
// lock of first before first goes on.
func (e *env) race(t *testing.T, after string, first, second func() error) raced {
	t.Helper()
	conn, err := pgx.ConnectConfig(t.Context(), e.pool.Config().ConnConfig.Copy())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(context.Background()) }()
	for _, sql := range []string{
		`CREATE FUNCTION test_pause() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN PERFORM pg_advisory_xact_lock(1); RETURN NEW; END $$`,
		`CREATE TRIGGER test_pause AFTER ` + after + ` FOR EACH ROW EXECUTE FUNCTION test_pause()`,
		`SELECT pg_advisory_lock(1)`,
	} {
		if _, err := conn.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	run := func(f func() error) <-chan error {
		done := make(chan error, 1)
		go func() { done <- f() }()
		return done
	}
	// waiters reports whether n transactions wait for a lock.
	waiters := func(n int) bool {
		var got int
		if err := conn.QueryRow(t.Context(), `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&got); err != nil {
			t.Fatal(err)
		}
		return got >= n
	}
	deadline := time.Now().Add(30 * time.Second)
	poll := func() {
		if time.Now().After(deadline) {
			t.Fatal("the transactions did not reach the expected locks")
		}
		time.Sleep(10 * time.Millisecond)
	}
	firstDone := run(first)
	for !waiters(1) {
		poll()
	}
	secondDone := run(second)
	for len(secondDone) == 0 && !waiters(2) {
		poll()
	}
	if _, err := conn.Exec(t.Context(), `SELECT pg_advisory_unlock(1)`); err != nil {
		t.Fatal(err)
	}
	return raced{first: <-firstDone, second: <-secondDone}
}
