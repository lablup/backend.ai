package main

import (
	"context"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/reconcile"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/worker/app"
	revisioncontentjob "github.com/lablup/backend.ai/internal/worker/periodic/revisioncontent"
)

// The Worker of v2 finishes the rollouts and rollbacks v1 had begun: the deployment ends ready, and
// its primary replica group serves all the traffic, the new revision after a rollout (blue-green or
// the first rolling one) and the revision it served before after a rollback.
func TestTheWorkerFinishesTheRolloutsOfAnUpgradedDatabase(t *testing.T) {
	t.Parallel()
	pool := migrated(t, upgradedSchema)
	// With execution environments the worker writes addresses, as a deployed one does: the
	// upgraded resource groups name none, so the frontends fail and no rollout waits for them.
	c, err := app.Options{
		Environments: &app.EnvironmentsOptions{},
		Postgres:     db.Options{URL: dbtest.URL(t, pool)},
		AcquireDelay: 10 * time.Millisecond,
		// A model revision is completed only once its ports are filled; a pass that runs
		// before that leaves it waiting for the next interval.
		RevisionContent: revisioncontentjob.Options{Interval: time.Second},
		Machine: reconcile.Options{
			PollInterval: 100 * time.Millisecond,
			ScanGap:      10 * time.Millisecond,
			Backoff:      reconcile.Backoff{Base: 100 * time.Millisecond, Max: time.Second},
		},
	}.Complete()
	if err != nil {
		t.Fatal(err)
	}
	w, err := app.New(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := w.Stop(context.Background()); err != nil {
			t.Log(err)
		}
	})

	// What each deployment ends with.
	want := map[string]string{}
	for _, d := range v1Deployments() {
		if !d.deploying() {
			continue
		}
		revision := d.rollout()
		if d.sub == "deploying_rolling_back" {
			revision = d.serving()
		}
		want[d.id()] = d.name + " ready, weight 100, target none, revision " + revision
	}
	got := map[string]string{}
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.After(time.Minute)
	for done := false; !done; {
		// No runtime runs the replica sessions here, so the test starts and ends them.
		if _, err := pool.Exec(t.Context(), `UPDATE sessions SET state = 'running', state_changed_at = now()
			WHERE state = 'pending' AND replica_id IS NOT NULL`); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(t.Context(), `UPDATE sessions SET state = 'terminated', state_changed_at = now(), terminated_at = now()
			WHERE state = 'terminating' AND replica_id IS NOT NULL`); err != nil {
			t.Fatal(err)
		}
		done = true
		for id, line := range want {
			var found string
			if err := pool.QueryRow(t.Context(), `SELECT d.name || ' ' || d.state || ', weight ' || COALESCE(g.traffic_weight::text, 'none')
				|| ', target ' || COALESCE(d.target_replica_group_id::text, 'none') || ', revision ' || COALESCE(g.current_revision_id::text, '')
				FROM deployments d LEFT JOIN replica_groups g ON g.id = d.primary_replica_group_id WHERE d.id = $1`, id).Scan(&found); err != nil {
				t.Fatal(err)
			}
			got[id] = found
			done = done && found == line
		}
		select {
		case <-ticker.C:
		case <-deadline:
			done = true
		}
	}
	for id, line := range want {
		if got[id] != line {
			t.Errorf("deployment %s\n got %s\nwant %s", id, got[id], line)
		}
	}
}

// The policies of v1 are settings v2 accepts.
func TestTheStrategySettingsOfAnUpgradedDatabase(t *testing.T) {
	t.Parallel()
	pool := migrated(t, upgradedSchema)
	rows, err := pool.Query(t.Context(), `SELECT name, strategy, strategy_settings FROM deployments`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var name, strategy string
		var settings []byte
		if err := rows.Scan(&name, &strategy, &settings); err != nil {
			t.Fatal(err)
		}
		if err := deployment.CheckStrategy("test", strategy, settings); err != nil {
			t.Errorf("%s: %s %s: %v", name, strategy, settings, err)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}
