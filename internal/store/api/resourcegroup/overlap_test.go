package resourcegroupstore_test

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
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
	workeragent "github.com/lablup/backend.ai/internal/store/worker/agent"
	leasestore "github.com/lablup/backend.ai/internal/store/worker/lease"
)

// overlap is a resource group in the cluster held and, when key is set, with its value "a". next
// is another cluster of the same kind.
type overlap struct {
	*env
	group      entity.ResourceGroupID
	held, next entity.ExecutionEnvironmentID
	key        bool
}

func newOverlap(t *testing.T, key bool) *overlap {
	t.Helper()
	o := &overlap{env: newEnv(t), key: key}
	o.held, o.next = o.cluster(t, "one"), o.cluster(t, "two")
	o.group = o.create(t, "gpu").ID
	if _, err := o.store.Update(o.admin, o.group, o.input(o.held, "a")); err != nil {
		t.Fatal(err)
	}
	return o
}

func (o *overlap) cluster(t *testing.T, name string) entity.ExecutionEnvironmentID {
	t.Helper()
	if o.key {
		return o.addCluster(t, name)
	}
	old := o.create(t, "old-"+name)
	var id uuid.UUID
	if err := o.pool.QueryRow(t.Context(), `INSERT INTO execution_environments (name, kind, resource_group_id)
		VALUES ($1, 'fake', $2) RETURNING id`, name, old.ID.UUID()).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.ExecutionEnvironmentKind](id)
}

// input moves a group to the cluster, with the value when the cluster has a node label key.
func (o *overlap) input(cluster entity.ExecutionEnvironmentID, value string) resourcegroup.UpdateInput {
	if o.key {
		return clusterInput(cluster, value)
	}
	return clusterInput(cluster)
}

// reporter returns the first report of a node of the held cluster, under its lease.
func (o *overlap) reporter(t *testing.T) func() (agent.ReportResult, error) {
	t.Helper()
	agents, err := workeragent.New(o.pool)
	if err != nil {
		t.Fatal(err)
	}
	leases, err := leasestore.New(o.pool)
	if err != nil {
		t.Fatal(err)
	}
	lease, ok, err := leases.TryAcquire(t.Context(), executionenvironment.LeaseName(o.held), "worker-1", time.Minute)
	if err != nil || !ok {
		t.Fatalf("TryAcquire = %v, %v", ok, err)
	}
	value := "a"
	w := agent.EnvironmentWrite{Environment: o.held, Lease: lease, ResourceGroup: &o.group}
	r := agent.Report{
		Name: executionenvironment.ClusterAgentName("one", "node-1"), ObservedAt: time.Now(), Status: agent.StatusAlive,
		Architecture: "x86_64", Version: "k8s", NodeLabelValue: &value,
	}
	return func() (agent.ReportResult, error) { return agents.ReportFromEnvironment(context.Background(), w, r) }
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

// No agent stays in a resource group of a cluster that is not its own.
func TestAFirstReportAndAClusterChangeAtTheSameTime(t *testing.T) {
	for name, tc := range map[string]struct{ key, reportFirst bool }{
		"label key, report first":    {key: true, reportFirst: true},
		"label key, change first":    {key: true},
		"no label key, report first": {reportFirst: true},
		"no label key, change first": {},
	} {
		t.Run(name, func(t *testing.T) {
			o := newOverlap(t, tc.key)
			send := o.reporter(t)
			var res agent.ReportResult
			report := func() (err error) {
				res, err = send()
				return err
			}
			change := func() error {
				_, err := o.store.Update(o.admin, o.group, o.input(o.next, "a"))
				return err
			}
			cluster, agents := o.next, 0
			if tc.reportFirst {
				cluster, agents = o.held, 1
				got := o.race(t, "INSERT ON agents", report, change)
				if got.first != nil || !errors.Is(got.second, errcode.Conflict) {
					t.Fatalf("report = %v, change = %v, want nil and a conflict", got.first, got.second)
				}
			} else {
				got := o.race(t, "UPDATE ON resource_groups", change, report)
				if got.first != nil || got.second != nil || res.Registered {
					t.Fatalf("change = %v, report = %+v, %v, want no agent", got.first, res, got.second)
				}
			}
			var all, foreign int
			if err := o.pool.QueryRow(t.Context(), `SELECT count(*), count(*) FILTER (WHERE g.execution_environment_id IS DISTINCT FROM a.execution_environment_id)
				FROM agents a JOIN resource_groups g ON g.id = a.resource_group_id`).Scan(&all, &foreign); err != nil {
				t.Fatal(err)
			}
			if all != agents || foreign != 0 {
				t.Errorf("agents = %d, of another cluster = %d, want %d and 0", all, foreign, agents)
			}
			got, err := o.store.Get(o.admin, o.group)
			if err != nil || got.ExecutionEnvironmentID == nil || *got.ExecutionEnvironmentID != cluster {
				t.Errorf("cluster of the group = %v, %v, want %v", got.ExecutionEnvironmentID, err, cluster)
			}
		})
	}
}

// The test transaction runs the writes of the execution environment store on the cluster a group
// leaves: it locks the environment and then writes the group. Neither side ends in a deadlock.
func TestAWriteOfAClusterAndAnotherWriteOfItsGroup(t *testing.T) {
	const (
		values = `DELETE FROM resource_group_node_label_values WHERE execution_environment_id = @held`
		leave  = `UPDATE resource_groups SET execution_environment_id = NULL WHERE execution_environment_id = @held`
		remove = `DELETE FROM execution_environments WHERE id = @held`
	)
	for name, tc := range map[string]struct {
		lock   string
		writes []string
		report bool
	}{
		"delete, then a change of the cluster": {lock: "FOR UPDATE", writes: []string{values, leave, remove}},
		"update, then a change of the cluster": {lock: "FOR NO KEY UPDATE", writes: []string{values, leave}},
		"delete, then a first report":          {lock: "FOR UPDATE", writes: []string{values, leave, remove}, report: true},
	} {
		t.Run(name, func(t *testing.T) {
			o := newOverlap(t, true)
			var res agent.ReportResult
			other := func() error {
				_, err := o.store.Update(o.admin, o.group, o.input(o.next, "a"))
				return err
			}
			if tc.report {
				send := o.reporter(t)
				other = func() (err error) {
					res, err = send()
					return err
				}
			}
			args := pgx.NamedArgs{"held": o.held.UUID()}
			var done <-chan error
			err := pgx.BeginFunc(t.Context(), o.pool, func(tx pgx.Tx) error {
				if _, err := tx.Exec(t.Context(), `SELECT 1 FROM execution_environments WHERE id = @held `+tc.lock, args); err != nil {
					return err
				}
				// The other transaction starts after the first write and the rest follow once it waits.
				if _, err := tx.Exec(t.Context(), tc.writes[0], args); err != nil {
					return err
				}
				done = start(other)
				o.waitLocked(t, 1, done)
				for _, sql := range tc.writes[1:] {
					if _, err := tx.Exec(t.Context(), sql, args); err != nil {
						return err
					}
				}
				return nil
			})
			if err != nil {
				t.Fatalf("the write of the cluster = %v", err)
			}
			got := <-done
			if tc.report {
				if got != nil || res.Registered {
					t.Errorf("report = %+v, %v, want no agent", res, got)
				}
			} else if !errors.Is(got, errcode.Conflict) {
				t.Errorf("the change of the cluster = %v, want a conflict", got)
			}
		})
	}
}

func TestAnUpdateThatWaitedReturnsTheStoredValues(t *testing.T) {
	for name, move := range map[string]bool{"other values": false, "another cluster": true} {
		t.Run(name, func(t *testing.T) {
			o := newOverlap(t, true)
			cluster := o.held
			if move {
				cluster = o.next
			}
			var second resourcegroup.ResourceGroup
			got := o.race(t, "UPDATE ON resource_groups", func() error {
				_, err := o.store.Update(o.admin, o.group, o.input(cluster, "b"))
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
