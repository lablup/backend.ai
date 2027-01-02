package app_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/reconcile"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
	"github.com/lablup/backend.ai/internal/worker/app"
)

func TestEveryTableWithALifecycleHasARegisteredMachine(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	c, err := app.Options{Postgres: db.Options{URL: dbtest.URL(t, pool)}, Holder: "holder"}.Complete()
	if err != nil {
		t.Fatal(err)
	}
	w, err := app.New(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Stop(t.Context()) })

	rows, err := pool.Query(t.Context(), `SELECT table_name FROM information_schema.columns
		WHERE table_schema = 'public' AND column_name IN ('state', 'desired_state')
		GROUP BY table_name HAVING count(*) = 2 ORDER BY table_name`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	registered := slices.Sorted(slices.Values(app.Machines(w)))
	slots := map[string]app.MachineSlot{}
	for _, s := range app.MachineSlots() {
		slots[s.Table] = s
	}
	var want []entity.Type
	seen := map[string]bool{}
	for rows.Next() {
		var table string
		if err := rows.Scan(&table); err != nil {
			t.Fatal(err)
		}
		seen[table] = true
		s, ok := slots[table]
		if !ok {
			t.Fatalf("the table %s has state and desired_state: add its slot to machineSlots in machines.go and its file machine_<entity>.go", table)
		}
		if s.Built {
			want = append(want, s.Type)
			want = append(want, s.Fields...)
		} else if slices.Contains(registered, s.Type) {
			t.Fatalf("the slot of %s is unbuilt but its Machine is registered", table)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	for table := range slots {
		if !seen[table] {
			t.Fatalf("machineSlots lists %s, which has no state and desired_state: remove it", table)
		}
	}
	slices.Sort(want)
	if !slices.Equal(registered, want) {
		t.Fatalf("registered Machines = %v, want one for each built slot: %v", registered, want)
	}
}

const (
	// waitFor bounds the wait for the worker to act; its poll is an hour, so only the
	// wake-up makes it act in time.
	waitFor = 30 * time.Second
	// checkEvery is the gap between two checks of waitUntil.
	checkEvery = 50 * time.Millisecond
	// stopWithin bounds the stop of a worker at the end of a test.
	stopWithin = 10 * time.Second
	// acquireDelay is app.Options.AcquireDelay of a test that waits for leased work. With the
	// default of 1s the worker takes its last lease some 40s after its start, past waitFor.
	acquireDelay = time.Millisecond
)

// waitUntil checks cond until it holds or waitFor passes.
func waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(waitFor)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("%s did not happen within %s", what, waitFor)
		}
		select {
		case <-t.Context().Done():
			t.Fatal(t.Context().Err())
		case <-time.After(checkEvery):
		}
	}
}

// domainRows returns the number of domains named name.
func domainRows(t *testing.T, pool *pgxpool.Pool, name string) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM domains WHERE name = $1`, name).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// The assembled worker purges a domain whose purge is requested when the wake-up of its
// type arrives. The domain is written with SQL, since the worker app does not import an
// API store.
func TestTheWorkerPurgesADomainOnTheWakeUp(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	c, err := app.Options{
		Postgres:     db.Options{URL: dbtest.URL(t, pool)},
		Holder:       "holder",
		Machine:      reconcile.Options{PollInterval: time.Hour},
		AcquireDelay: acquireDelay,
	}.Complete()
	if err != nil {
		t.Fatal(err)
	}
	w, err := app.New(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), stopWithin)
		defer cancel()
		if err := w.Stop(ctx); err != nil {
			t.Errorf("stop: %v", err)
		}
	})
	if err := w.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "the lease of the domain", func() bool {
		var n int
		err := pool.QueryRow(t.Context(), `SELECT count(*) FROM leases WHERE name = 'domain' AND holder = 'holder' AND expires_at > now()`).Scan(&n)
		if err != nil {
			t.Fatal(err)
		}
		return n == 1
	})

	if _, err := pool.Exec(t.Context(), `INSERT INTO domains (name, state, desired_state, deleted_at) VALUES ('gone', 'deleted', 'purged', now())`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `SELECT pg_notify($1, $2)`, wakeup.Channel, string(entity.DomainKind{}.Type())); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "the purge of the domain", func() bool { return domainRows(t, pool, "gone") == 0 })
}

// The assembled worker deletes a purging project whose children are a model card and its
// vfolder: the card goes, the vfolder is purged, then the project. The rows are written with
// SQL, since the worker app does not import an API store.
func TestTheWorkerPurgesAProjectWithAModelCard(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	c, err := app.Options{
		Postgres:     db.Options{URL: dbtest.URL(t, pool)},
		Holder:       "holder",
		Machine:      reconcile.Options{PollInterval: checkEvery},
		AcquireDelay: acquireDelay,
	}.Complete()
	if err != nil {
		t.Fatal(err)
	}
	var project string
	if err := pool.QueryRow(t.Context(), `WITH d AS (INSERT INTO domains (name, state) VALUES ('home', 'ready') RETURNING id),
		pp AS (INSERT INTO project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ('gone', 0, 0, 0) RETURNING name),
		p AS (INSERT INTO projects (name, total_resource_slots, allowed_vfolder_hosts, resource_policy, type, domain_id, state, desired_state, deleted_at)
			SELECT 'gone', '{}', '{}', pp.name, 'general', d.id, 'purging', 'purged', now() FROM d, pp RETURNING id),
		v AS (INSERT INTO vfolders (name, project_id, unmanaged_path, quota_scope_id, usage_mode, cloneable, default_mount_permission, state)
			SELECT 'model', p.id, '/mnt/model', 'user:x', 'model', false, 'rw', 'ready' FROM p RETURNING id, project_id)
		INSERT INTO model_cards (name, project_id, vfolder_id, access_level) SELECT 'card', v.project_id, v.id, 'internal' FROM v RETURNING project_id::text`).Scan(&project); err != nil {
		t.Fatal(err)
	}
	w, err := app.New(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), stopWithin)
		defer cancel()
		if err := w.Stop(ctx); err != nil {
			t.Errorf("stop: %v", err)
		}
	})
	if err := w.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "the purge of the project", func() bool {
		var n int
		if err := pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM projects WHERE id = $1) + (SELECT count(*) FROM vfolders WHERE project_id = $1)`, project).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n == 0
	})
}
