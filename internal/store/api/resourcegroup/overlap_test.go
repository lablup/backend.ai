package resourcegroupstore_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
)

// overlap is a resource group in the cluster held with its value "a". next is another cluster of
// the same kind.
type overlap struct {
	*env
	group      entity.ResourceGroupID
	held, next entity.ExecutionEnvironmentID
}

func newOverlap(t *testing.T) *overlap {
	t.Helper()
	o := &overlap{env: newEnv(t)}
	o.held, o.next = o.addCluster(t, "one"), o.addCluster(t, "two")
	o.group = o.create(t, "gpu").ID
	if _, err := o.store.Update(o.admin, o.group, clusterInput(o.held, "a")); err != nil {
		t.Fatal(err)
	}
	return o
}

// start runs f on a goroutine of its own.
func start(f func() error) <-chan error {
	done := make(chan error, 1)
	go func() { done <- f() }()
	return done
}

// waitLocked returns once n transactions of the database wait for a lock or done has a result.
func (e *env) waitLocked(t *testing.T, n int, done <-chan error) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for waiting := 0; waiting < n && len(done) == 0; {
		if time.Now().After(deadline) {
			t.Fatal("the transactions did not reach the expected locks")
		}
		if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
	}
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
	firstDone := start(first)
	e.waitLocked(t, 1, firstDone)
	secondDone := start(second)
	e.waitLocked(t, 2, secondDone)
	if _, err := conn.Exec(t.Context(), `SELECT pg_advisory_unlock(1)`); err != nil {
		t.Fatal(err)
	}
	return raced{first: <-firstDone, second: <-secondDone}
}

func TestAnUpdateThatWaitedReturnsTheStoredValues(t *testing.T) {
	for name, move := range map[string]bool{"other values": false, "another cluster": true} {
		t.Run(name, func(t *testing.T) {
			o := newOverlap(t)
			cluster := o.held
			if move {
				cluster = o.next
			}
			var second resourcegroup.ResourceGroup
			got := o.race(t, "UPDATE ON resource_groups", func() error {
				_, err := o.store.Update(o.admin, o.group, clusterInput(cluster, "b"))
				return err
			}, func() (err error) {
				second, err = o.store.Update(o.admin, o.group, resourcegroup.UpdateInput{Description: patch.Set("second")})
				return err
			})
			if got.first != nil || got.second != nil {
				t.Fatalf("updates = %v, %v", got.first, got.second)
			}
			checkCluster(t, second, &cluster, "b")
			o.wantCluster(t, o.group, &cluster, "b")
		})
	}
}
