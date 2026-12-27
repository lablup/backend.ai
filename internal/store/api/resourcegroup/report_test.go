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

func firstReport(group string) agent.Report {
	return agent.Report{Name: "a1", ResourceGroup: group, ObservedAt: time.Now(), Status: agent.StatusAlive, Architecture: "x86_64", Version: "1"}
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

	reported := start(func() error {
		_, err := reporter.Report(limit, firstReport("gpu"))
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
		reported = start(func() error {
			_, err := reporter.Report(limit, firstReport("gpu"))
			return err
		})
		e.waitLocked(t, 1, reported)
		changed = start(func() error {
			_, err := e.store.Update(admin, rg.ID, clusterInput(cluster, "a"))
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
