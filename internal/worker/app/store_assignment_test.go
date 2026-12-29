package app_test

import (
	"context"
	"errors"
	"net/netip"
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
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/session"
	agentstore "github.com/lablup/backend.ai/internal/store/api/agent"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
	workeragent "github.com/lablup/backend.ai/internal/store/worker/agent"
	leasestore "github.com/lablup/backend.ai/internal/store/worker/lease"
	workersession "github.com/lablup/backend.ai/internal/store/worker/session"
	"github.com/lablup/backend.ai/internal/store/worker/session/sessiontest"
)

type storeDropAudit struct{}

func (storeDropAudit) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

type storeDropWake struct{}

func (storeDropWake) Notify(entity.Type) {}

type storeAgentEnv struct {
	pool  *pgxpool.Pool
	store *agentstore.Store
	// reporter stores the reports of the agents.
	reporter *workeragent.Store
	admin    context.Context
	user     context.Context
	group    entity.ResourceGroupID
}

func storeUserCtx(role rbac.SystemRole) context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	user := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	u := requestctx.ActorUser{ID: user, Role: role}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

// buildStoreAgentStore builds the store on the pool with the recorder.
func buildStoreAgentStore(t *testing.T, pool *pgxpool.Pool, singletons rbacstore.Singletons, recorder audit.Recorder) *agentstore.Store {
	t.Helper()
	store, err := agentstore.New(agentstore.Deps{
		Pools:     db.NewPools(pool, nil, nil, ""),
		Gate:      rbacstore.NewGate(rbacstore.NewReader(), singletons),
		Audit:     recorder,
		Graph:     graph.New(),
		History:   history.New(),
		Positions: writepos.New(),
		Wakeup:    storeDropWake{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return store
}

// newStoreAgentEnv builds the store on a test database with a default resource group and the slot types
// cpu and mem; the test is skipped under -short.
func newStoreAgentEnv(t *testing.T) *storeAgentEnv {
	t.Helper()
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	store := buildStoreAgentStore(t, pool, singletons, storeDropAudit{})
	reporter, err := workeragent.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	e := &storeAgentEnv{pool: pool, store: store, reporter: reporter, admin: storeUserCtx(rbac.Superadmin), user: storeUserCtx(rbac.User)}
	for _, name := range []string{"cpu", "mem"} {
		if _, err := pool.Exec(t.Context(), `INSERT INTO resource_slot_types (slot_name, slot_type) VALUES ($1, 'count') ON CONFLICT DO NOTHING`, name); err != nil {
			t.Fatal(err)
		}
	}
	e.group = e.resourceGroup(t, "default", true)
	return e
}

// resourceGroup inserts a resource group with its permission graph node.
func (e *storeAgentEnv) resourceGroup(t *testing.T, name string, isDefault bool) entity.ResourceGroupID {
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

func storeEpoch() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }

func storeReport(name string, at time.Time) agent.Report {
	return agent.Report{
		Name: name, ObservedAt: at, Status: agent.StatusAlive, Architecture: "x86_64", Version: "1.0",
		Capacities: []agent.Capacity{{SlotName: "cpu", Capacity: "4"}},
	}
}

func (e *storeAgentEnv) agentByName(t *testing.T, name string) agent.Agent {
	t.Helper()
	res, err := e.store.GlobalSearch(e.admin, agent.SearchInput{Filter: agent.Filter{Name: &query.StringFilter{Equals: &name}}})
	if err != nil || len(res.Items) != 1 {
		t.Fatalf("GlobalSearch(%s) = %+v, %v", name, res, err)
	}
	return res.Items[0]
}

// assigner returns a placement of the sessions, as the worker runs it.
func (e *storeAgentEnv) assigner(t *testing.T, ids ...uuid.UUID) func() error {
	t.Helper()
	wake, err := wakeup.New(e.pool, wakeup.Options{})
	if err != nil {
		t.Fatal(err)
	}
	secrets, err := secretcol.Config{}.Pool()
	if err != nil {
		t.Fatal(err)
	}
	store, err := workersession.New(e.pool, wake, secrets, workersession.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var schedule session.Transition
	for _, tr := range session.Transitions() {
		if tr.Phase == session.PhaseSchedule && tr.From == session.StatePending {
			schedule = tr
		}
	}
	sessions := make([]entity.SessionID, 0, len(ids))
	for _, id := range ids {
		sessions = append(sessions, entity.NewID[entity.SessionKind](id))
	}
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())
	return func() error {
		_, err := store.Apply(ctx, schedule, sessions, 0)
		return err
	}
}

// environmentReport registers the agent of a node of an execution environment of the default
// group, and returns a later report of the node from the environment moved to group. The later
// storeReport has no capacities, so it does not wait for the reservation of an assignment.
func (e *storeAgentEnv) environmentReport(t *testing.T, group entity.ResourceGroupID) (string, func() error) {
	t.Helper()
	var envID uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO execution_environments (name, kind) VALUES ('cluster-a', 'fake') RETURNING id`).Scan(&envID); err != nil {
		t.Fatal(err)
	}
	id := entity.NewID[entity.ExecutionEnvironmentKind](envID)
	if _, err := e.pool.Exec(t.Context(), `UPDATE resource_groups SET execution_environment_id = $1 WHERE id = ANY($2::uuid[])`,
		envID, []uuid.UUID{e.group.UUID(), group.UUID()}); err != nil {
		t.Fatal(err)
	}
	leases, err := leasestore.New(e.pool)
	if err != nil {
		t.Fatal(err)
	}
	lease, ok, err := leases.TryAcquire(t.Context(), executionenvironment.LeaseName(id), "worker-1", time.Minute)
	if err != nil || !ok {
		t.Fatalf("TryAcquire = %v, %v", ok, err)
	}
	name := executionenvironment.ClusterAgentName("cluster-a", "node-1")
	send := func(r agent.Report, group entity.ResourceGroupID) error {
		_, err := e.reporter.ReportFromEnvironment(t.Context(), agent.EnvironmentWrite{Environment: id, Lease: lease, ResourceGroup: &group}, r)
		return err
	}
	if err := send(storeReport(name, storeEpoch()), e.group); err != nil {
		t.Fatal(err)
	}
	later := storeReport(name, storeEpoch().Add(time.Second))
	later.Capacities = nil
	return name, func() error { return send(later, group) }
}

// raced are the errors of the two transactions of race.
type storeRaced struct{ first, second error }

// race runs first and then second while first holds its transaction open: a trigger on the
// statement `after` of first waits for an advisory lock of the test. second ends or waits for a
// lock of first before first goes on.
func (e *storeAgentEnv) race(t *testing.T, after string, first, second func() error) storeRaced {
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
	return storeRaced{first: <-firstDone, second: <-secondDone}
}

// The change of the agent an assignment races with.
const (
	storeChangeMove          = "move"
	storeChangeReport        = "report"
	storeChangeUnschedulable = "unschedulable"
)

// A change of the agent that runs at the same time as its assignment never leaves a session on an
// agent of another resource group, and a session is not placed on an agent that stopped being
// schedulable after it was picked. A session on another agent is placed.
func TestAnAssignmentAndAChangeOfItsAgentAtTheSameTime(t *testing.T) {
	for name, tc := range map[string]struct {
		change      string
		changeFirst bool
	}{
		"move, then assignment":          {change: storeChangeMove, changeFirst: true},
		"assignment, then move":          {change: storeChangeMove},
		"report, then assignment":        {change: storeChangeReport, changeFirst: true},
		"assignment, then report":        {change: storeChangeReport},
		"unschedulable, then assignment": {change: storeChangeUnschedulable, changeFirst: true},
	} {
		t.Run(name, func(t *testing.T) {
			e := newStoreAgentEnv(t)
			other := e.resourceGroup(t, "other", false)
			third := e.resourceGroup(t, "third", false)
			rows := sessiontest.New(t, e.pool)
			var agentName string
			var change func() error
			if tc.change == storeChangeReport {
				agentName, change = e.environmentReport(t, other)
			} else {
				agentName = "agent-1"
				if _, err := e.reporter.Report(t.Context(), storeReport(agentName, storeEpoch())); err != nil {
					t.Fatal(err)
				}
			}
			a := e.agentByName(t, agentName)
			bystander := storeReport("bystander", storeEpoch())
			bystander.ResourceGroup = "third"
			if _, err := e.reporter.Report(t.Context(), bystander); err != nil {
				t.Fatal(err)
			}
			after := `UPDATE OF resource_group_id ON agents`
			switch tc.change {
			case storeChangeMove:
				change = func() error {
					_, err := e.store.Move(e.admin, agent.MoveInput{ID: a.ID, ResourceGroupID: other, Policy: agent.PolicyTerminate})
					return err
				}
			case storeChangeUnschedulable:
				after = `UPDATE OF schedulable ON agents`
				change = func() error {
					off := false
					_, err := e.store.Update(e.admin, a.ID, agent.UpdateInput{Schedulable: &off})
					return err
				}
			}
			sid, kernel := rows.AddSession(e.group.UUID(), "a")
			beside, _ := rows.AddSession(third.UUID(), "beside")
			assign := e.assigner(t, sid, beside)

			var changeErr, assignErr error
			if tc.changeFirst {
				got := e.race(t, after, change, assign)
				changeErr, assignErr = got.first, got.second
			} else {
				got := e.race(t, `UPDATE OF agent_id ON kernels`, assign, change)
				assignErr, changeErr = got.first, got.second
			}
			if assignErr != nil {
				t.Fatalf("Apply = %v", assignErr)
			}
			if tc.change == storeChangeMove && !tc.changeFirst {
				if !errors.Is(changeErr, errcode.Conflict) {
					t.Fatalf("Move of the assigned agent = %v, want Conflict", changeErr)
				}
			} else if changeErr != nil {
				t.Fatalf("change = %v", changeErr)
			}

			var mismatched int
			err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM kernels k JOIN sessions s ON s.id = k.session_id JOIN agents a ON a.id = k.agent_id
				WHERE a.resource_group_id <> s.resource_group_id`).Scan(&mismatched)
			if err != nil || mismatched != 0 {
				t.Fatalf("kernels on an agent of another resource group = %d, %v", mismatched, err)
			}
			state, placed := "preparing", true
			if tc.changeFirst {
				state, placed = "pending", false
			}
			if got := rows.State(sid); got != state {
				t.Fatalf("state of the session = %s, want %s", got, state)
			}
			if got := rows.State(beside); got != "preparing" {
				t.Fatalf("state of the session of the other agent = %s, want preparing", got)
			}
			var assigned bool
			var reserved int
			err = e.pool.QueryRow(t.Context(), `SELECT k.agent_id IS NOT NULL, r.reserved::int FROM kernels k, agent_resources r
				WHERE k.id = $1 AND r.agent_id = $2`, kernel, a.ID.UUID()).Scan(&assigned, &reserved)
			if err != nil || assigned != placed || (reserved != 0) != placed {
				t.Fatalf("assigned = %v, reserved = %d, %v, want placed %v", assigned, reserved, err, placed)
			}
		})
	}
}
