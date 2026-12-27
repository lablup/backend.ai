package resourcegroupstore_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/store/common/groupcluster"
	workeragent "github.com/lablup/backend.ai/internal/store/worker/agent"
)

// waitForLockWaiters returns when n transactions of the database wait on a lock.
func (e *env) waitForLockWaiters(ctx context.Context, t *testing.T, n int) {
	t.Helper()
	for {
		var waiting int
		if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting); err != nil {
			t.Fatalf("waiting for %d lock waits: %v", n, err)
		}
		if waiting >= n {
			return
		}
	}
}

func firstReport(group string) agent.Report {
	return agent.Report{Name: "a1", ResourceGroup: group, ObservedAt: time.Now(), Status: agent.StatusAlive, Architecture: "x86_64", Version: "1"}
}

// receive is the error the goroutine sends, before the limit.
func receive(ctx context.Context, t *testing.T, ch <-chan error) error {
	t.Helper()
	select {
	case err := <-ch:
		return err
	case <-ctx.Done():
		t.Fatal("the call did not end")
		return nil
	}
}

func TestARegistrationThatWaitsForAClusterChangeIsAConflict(t *testing.T) {
	e := newEnv(t)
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

	reported := make(chan error, 1)
	go func() {
		_, err := reporter.Report(limit, firstReport("gpu"))
		reported <- err
	}()
	e.waitForLockWaiters(limit, t, 1)
	if err := change.Commit(limit); err != nil {
		t.Fatal(err)
	}
	if err := receive(limit, t, reported); !errors.Is(err, errcode.Conflict) {
		t.Errorf("Report = %v, want Conflict", err)
	}
	var agents int
	if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM agents`).Scan(&agents); err != nil || agents != 0 {
		t.Errorf("agents = %d, %v, want none", agents, err)
	}
}

// An uncommitted agent of the same name holds the registration after its check of the group.
func TestAClusterChangeThatWaitsForARegistrationIsAConflict(t *testing.T) {
	e := newEnv(t)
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
	reported, changed := make(chan error, 1), make(chan error, 1)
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
		go func() {
			_, err := reporter.Report(limit, firstReport("gpu"))
			reported <- err
		}()
		e.waitForLockWaiters(limit, t, 1)
		go func() {
			_, err := e.store.Update(admin, rg.ID, clusterInput(cluster, "a"))
			changed <- err
		}()
		e.waitForLockWaiters(limit, t, 2)
	}()
	if err := receive(limit, t, reported); err != nil {
		t.Errorf("Report = %v", err)
	}
	if err := receive(limit, t, changed); !errors.Is(err, errcode.Conflict) {
		t.Errorf("Update = %v, want Conflict", err)
	}
	e.wantCluster(t, rg.ID, nil)
}
