package app_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	resourcegroupstore "github.com/lablup/backend.ai/internal/store/api/resourcegroup"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/groupcluster"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
	workeragent "github.com/lablup/backend.ai/internal/store/worker/agent"
	leasestore "github.com/lablup/backend.ai/internal/store/worker/lease"
)

type storeGroupEnv struct {
	pool  *pgxpool.Pool
	store *resourcegroupstore.Store
	admin context.Context
}

func newStoreGroupEnv(t *testing.T) *storeGroupEnv {
	t.Helper()
	pool := migrationtest.New(t)
	ctx := t.Context()
	singletons, err := rbacstore.LoadSingletons(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	wake, err := wakeup.New(pool, wakeup.Options{})
	if err != nil {
		t.Fatal(err)
	}
	store, err := resourcegroupstore.New(resourcegroupstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: storeDropAudit{}, Positions: writepos.New()},
		Graph:    graph.New(),
		History:  history.New(),
		Wakeup:   wake,
	})
	if err != nil {
		t.Fatal(err)
	}
	e := &storeGroupEnv{pool: pool, store: store, admin: storeUserCtx(rbac.Superadmin)}
	var profile uuid.UUID
	err = pool.QueryRow(ctx, `SELECT id FROM scheduling_profiles WHERE is_default`).Scan(&profile)
	if errors.Is(err, pgx.ErrNoRows) {
		err = pool.QueryRow(ctx, `INSERT INTO scheduling_profiles (name, is_default, scheduler, handler_options)
			VALUES ('test-default', true, 'fifo', '{}') RETURNING id`).Scan(&profile)
	}
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *storeGroupEnv) create(t *testing.T, name string) resourcegroup.ResourceGroup {
	t.Helper()
	rg, err := e.store.Create(e.admin, resourcegroup.CreateInput{Name: name})
	if err != nil {
		t.Fatalf("create %s: %v", name, err)
	}
	return rg
}

// addCluster inserts an environment with a node label key.
func (e *storeGroupEnv) addCluster(t *testing.T, name string) entity.ExecutionEnvironmentID {
	t.Helper()
	var id uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO execution_environments (name, kind, node_label_key)
		VALUES ($1, 'fake', 'pool') RETURNING id`, name).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.ExecutionEnvironmentKind](id)
}

// wantCluster reads the group and compares its cluster and values.
func (e *storeGroupEnv) wantCluster(t *testing.T, id entity.ResourceGroupID, cluster *entity.ExecutionEnvironmentID, values ...string) {
	t.Helper()
	got, err := e.store.Get(e.admin, id)
	if err != nil {
		t.Fatal(err)
	}
	checkStoreCluster(t, got, cluster, values...)
}

func checkStoreCluster(t *testing.T, got resourcegroup.ResourceGroup, cluster *entity.ExecutionEnvironmentID, values ...string) {
	t.Helper()
	same := got.ExecutionEnvironmentID == nil && cluster == nil ||
		got.ExecutionEnvironmentID != nil && cluster != nil && *got.ExecutionEnvironmentID == *cluster
	if !same || got.NodeLabelValues == nil || !slices.Equal(got.NodeLabelValues, values) {
		t.Errorf("%s: cluster = %v %q, want %v %q", got.Name, got.ExecutionEnvironmentID, got.NodeLabelValues, cluster, values)
	}
}

func storeClusterInput(cluster entity.ExecutionEnvironmentID, values ...string) resourcegroup.UpdateInput {
	return resourcegroup.UpdateInput{ExecutionEnvironmentID: patch.Set(cluster), NodeLabelValues: values}
}

// storeOverlap is a resource group in the cluster held and, when key is set, with its value "a". next
// is another cluster of the same kind.
type storeOverlap struct {
	*storeGroupEnv
	group      entity.ResourceGroupID
	held, next entity.ExecutionEnvironmentID
	key        bool
}

func newStoreOverlap(t *testing.T, key bool) *storeOverlap {
	t.Helper()
	o := &storeOverlap{storeGroupEnv: newStoreGroupEnv(t), key: key}
	o.held, o.next = o.cluster(t, "one"), o.cluster(t, "two")
	o.group = o.create(t, "gpu").ID
	if _, err := o.store.Update(o.admin, o.group, o.input(o.held, "a")); err != nil {
		t.Fatal(err)
	}
	return o
}

func (o *storeOverlap) cluster(t *testing.T, name string) entity.ExecutionEnvironmentID {
	t.Helper()
	if o.key {
		return o.addCluster(t, name)
	}
	var id uuid.UUID
	if err := o.pool.QueryRow(t.Context(), `INSERT INTO execution_environments (name, kind)
		VALUES ($1, 'fake') RETURNING id`, name).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.ExecutionEnvironmentKind](id)
}

// input moves a group to the cluster, with the value when the cluster has a node label key.
func (o *storeOverlap) input(cluster entity.ExecutionEnvironmentID, value string) resourcegroup.UpdateInput {
	if o.key {
		return storeClusterInput(cluster, value)
	}
	return storeClusterInput(cluster)
}

// reporter returns the first report of a node of the held cluster, under its lease.
func (o *storeOverlap) reporter(t *testing.T) func() (agent.ReportResult, error) {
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

// storeStart runs f on a goroutine of its own.
func storeStart(f func() error) <-chan error {
	done := make(chan error, 1)
	go func() { done <- f() }()
	return done
}

// waitLocked returns once n transactions of the database wait for a lock or done has a result.
func (e *storeGroupEnv) waitLocked(t *testing.T, n int, done <-chan error) {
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

// storeClusterRaced are the errors of the two transactions of race.
type storeClusterRaced struct{ first, second error }

// race runs first and then second while first holds its transaction open: a trigger on the
// statement `after` of first waits for an advisory lock of the test. second ends or waits for a
// lock of first before first goes on.
func (e *storeGroupEnv) race(t *testing.T, after string, first, second func() error) storeClusterRaced {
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
	firstDone := storeStart(first)
	e.waitLocked(t, 1, firstDone)
	secondDone := storeStart(second)
	e.waitLocked(t, 2, secondDone)
	if _, err := conn.Exec(t.Context(), `SELECT pg_advisory_unlock(1)`); err != nil {
		t.Fatal(err)
	}
	return storeClusterRaced{first: <-firstDone, second: <-secondDone}
}

// No agent stays in a resource group of a cluster that is not its own.
func TestAFirstReportAndAClusterChangeAtTheSameTime(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ key, reportFirst bool }{
		"label key, report first":    {key: true, reportFirst: true},
		"label key, change first":    {key: true},
		"no label key, report first": {reportFirst: true},
		"no label key, change first": {},
	} {
		t.Run(name, func(t *testing.T) {
			o := newStoreOverlap(t, tc.key)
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
	t.Parallel()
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
			o := newStoreOverlap(t, true)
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
				done = storeStart(other)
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

func storeFirstReport(group string) agent.Report {
	return agent.Report{Name: "a1", ResourceGroup: group, ObservedAt: time.Now(), Status: agent.StatusAlive, Architecture: "x86_64", Version: "1"}
}

func TestARegistrationThatWaitsForAClusterChangeIsAConflict(t *testing.T) {
	t.Parallel()
	e := newStoreGroupEnv(t)
	cluster := e.addCluster(t, "one")
	rg := e.create(t, "gpu")
	reporter, err := workeragent.New(e.pool)
	if err != nil {
		t.Fatal(err)
	}
	limit, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	change, err := e.pool.Begin(limit)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = change.Rollback(context.Background()) }()
	selection := groupcluster.Selection{Group: rg.ID, Cluster: cluster, Values: []string{"a"}}
	if err := groupcluster.New().Set(limit, change, selection, errcode.Update); err != nil {
		t.Fatal(err)
	}

	reported := storeStart(func() error {
		_, err := reporter.Report(limit, storeFirstReport("gpu"))
		return err
	})
	e.waitLocked(t, 1, reported)
	if err := change.Commit(limit); err != nil {
		t.Fatal(err)
	}
	if err := <-reported; !errors.Is(err, errcode.Conflict) {
		t.Errorf("Report = %v, want Conflict", err)
	}
	var agents int
	if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM agents`).Scan(&agents); err != nil || agents != 0 {
		t.Errorf("agents = %d, %v, want none", agents, err)
	}
}

// An uncommitted agent of the same name holds the registration after its check of the group.
func TestAClusterChangeThatWaitsForARegistrationIsAConflict(t *testing.T) {
	t.Parallel()
	e := newStoreGroupEnv(t)
	cluster := e.addCluster(t, "one")
	rg := e.create(t, "gpu")
	reporter, err := workeragent.New(e.pool)
	if err != nil {
		t.Fatal(err)
	}
	limit, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	admin, cancelAdmin := context.WithTimeout(e.admin, 30*time.Second)
	defer cancelAdmin()
	var reported, changed <-chan error
	// The rollback at the return lets the registration go on.
	func() {
		name, err := e.pool.Begin(limit)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = name.Rollback(context.Background()) }()
		if _, err := name.Exec(limit, `INSERT INTO agents (name, resource_group_id, version, architecture)
			VALUES ('a1', $1, '1', 'x86_64')`, rg.ID.UUID()); err != nil {
			t.Fatal(err)
		}
		reported = storeStart(func() error {
			_, err := reporter.Report(limit, storeFirstReport("gpu"))
			return err
		})
		e.waitLocked(t, 1, reported)
		changed = storeStart(func() error {
			_, err := e.store.Update(admin, rg.ID, storeClusterInput(cluster, "a"))
			return err
		})
		e.waitLocked(t, 2, changed)
	}()
	if err := <-reported; err != nil {
		t.Errorf("Report = %v", err)
	}
	if err := <-changed; !errors.Is(err, errcode.Conflict) {
		t.Errorf("Update = %v, want Conflict", err)
	}
	e.wantCluster(t, rg.ID, nil)
}
