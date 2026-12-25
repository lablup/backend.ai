package agentstore_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
	leasestore "github.com/lablup/backend.ai/internal/store/worker/lease"
	workersession "github.com/lablup/backend.ai/internal/store/worker/session"
	"github.com/lablup/backend.ai/internal/store/worker/session/sessiontest"
)

// assigner returns a placement of the sessions, as the worker runs it.
func (e *env) assigner(t *testing.T, ids ...uuid.UUID) func() error {
	t.Helper()
	wake, err := wakeup.New(e.pool, wakeup.Options{})
	if err != nil {
		t.Fatal(err)
	}
	secrets, err := secretcol.Config{}.Pool()
	if err != nil {
		t.Fatal(err)
	}
	store, err := workersession.New(e.pool, wake, secrets)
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
// report has no capacities, so it does not wait for the reservation of an assignment.
func (e *env) environmentReport(t *testing.T, group entity.ResourceGroupID) (string, func() error) {
	t.Helper()
	var envID uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO execution_environments (name, kind, resource_group_id) VALUES ('cluster-a', 'fake', $1) RETURNING id`, e.group.UUID()).Scan(&envID); err != nil {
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
	if err := send(report(name, epoch()), e.group); err != nil {
		t.Fatal(err)
	}
	later := report(name, epoch().Add(time.Second))
	later.Capacities = nil
	return name, func() error { return send(later, group) }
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

// The change of the agent an assignment races with.
const (
	changeMove          = "move"
	changeReport        = "report"
	changeUnschedulable = "unschedulable"
)

// A change of the agent that runs at the same time as its assignment never leaves a session on an
// agent of another resource group, and a session is not placed on an agent that stopped being
// schedulable after it was picked. A session on another agent is placed.
func TestAnAssignmentAndAChangeOfItsAgentAtTheSameTime(t *testing.T) {
	for name, tc := range map[string]struct {
		change      string
		changeFirst bool
	}{
		"move, then assignment":          {change: changeMove, changeFirst: true},
		"assignment, then move":          {change: changeMove},
		"report, then assignment":        {change: changeReport, changeFirst: true},
		"assignment, then report":        {change: changeReport},
		"unschedulable, then assignment": {change: changeUnschedulable, changeFirst: true},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			other := e.resourceGroup(t, "other", false)
			third := e.resourceGroup(t, "third", false)
			rows := sessiontest.New(t, e.pool)
			var agentName string
			var change func() error
			if tc.change == changeReport {
				agentName, change = e.environmentReport(t, other)
			} else {
				agentName = "agent-1"
				if _, err := e.reporter.Report(t.Context(), report(agentName, epoch())); err != nil {
					t.Fatal(err)
				}
			}
			a := e.agentByName(t, agentName)
			bystander := report("bystander", epoch())
			bystander.ResourceGroup = "third"
			if _, err := e.reporter.Report(t.Context(), bystander); err != nil {
				t.Fatal(err)
			}
			after := `UPDATE OF resource_group_id ON agents`
			switch tc.change {
			case changeMove:
				change = func() error {
					_, err := e.store.Move(e.admin, agent.MoveInput{ID: a.ID, ResourceGroupID: other, Policy: agent.PolicyTerminate})
					return err
				}
			case changeUnschedulable:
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
			if tc.change == changeMove && !tc.changeFirst {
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
