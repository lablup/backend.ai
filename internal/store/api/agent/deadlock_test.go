package agentstore_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/agent"
)

// A forced move locks the agent and then the sessions, a placement the sessions and then the
// agent. The move that the database ends runs again and succeeds after the placement.
func TestAForcedMoveThatDeadlocksWithAPlacementRunsAgain(t *testing.T) {
	e := newEnv(t)
	other := e.resourceGroup(t, "other", false)
	if _, err := e.reporter.Report(t.Context(), report("agent-1", epoch())); err != nil {
		t.Fatal(err)
	}
	a := e.agentByName(t, "agent-1")
	session := e.holdBy(t, a.ID, false)

	limit, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	admin, cancelAdmin := context.WithTimeout(e.admin, 30*time.Second)
	defer cancelAdmin()
	placement, err := e.pool.Begin(limit)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = placement.Rollback(context.Background()) }()
	// The move waits first and finds the deadlock first: the placement never looks for one.
	if _, err := placement.Exec(limit, `SET LOCAL deadlock_timeout = '1min'`); err != nil {
		t.Fatal(err)
	}
	if _, err := placement.Exec(limit, `SELECT 1 FROM sessions WHERE id = $1 FOR UPDATE`, session); err != nil {
		t.Fatal(err)
	}

	moved := make(chan error, 1)
	go func() {
		_, err := e.store.Move(admin, agent.MoveInput{ID: a.ID, ResourceGroupID: other, Policy: agent.PolicyTerminate, Force: true})
		moved <- err
	}()
	waitForWaiter(limit, t, e, placement)
	if _, err := placement.Exec(limit, `SELECT 1 FROM agents WHERE id = $1 FOR SHARE`, a.ID.UUID()); err != nil {
		t.Fatalf("the placement: %v", err)
	}
	if err := placement.Commit(limit); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-moved:
		if err != nil {
			t.Fatalf("Move = %v", err)
		}
	case <-limit.Done():
		t.Fatal("the move did not end")
	}
	got, err := e.store.Get(e.admin, a.ID)
	if err != nil || got.ResourceGroupID != other {
		t.Errorf("group of the agent = %v, %v, want %v", got.ResourceGroupID, err, other)
	}
}

// waitForWaiter returns when another transaction of the database waits on a lock. It asks in
// tx, which holds the lock that is waited for.
func waitForWaiter(ctx context.Context, t *testing.T, e *env, tx pgx.Tx) {
	t.Helper()
	for {
		var waiting bool
		err := e.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock' AND pid <> $1)`, tx.Conn().PgConn().PID()).Scan(&waiting)
		if err != nil {
			t.Fatalf("waiting for the lock wait of the move: %v", err)
		}
		if waiting {
			return
		}
	}
}
