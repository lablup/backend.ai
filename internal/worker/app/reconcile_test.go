package app_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/reconcile"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
	"github.com/lablup/backend.ai/internal/worker/app"
)

// tableTypes maps a table that has state and desired_state to the entity type of its rows.
// A new table with a lifecycle needs a Machine in registerMachines and a line here.
func tableTypes() map[string]entity.Type {
	return map[string]entity.Type{"domains": entity.DomainKind{}.Type()}
}

// withoutMachineYet maps a table that has state and desired_state and no Machine yet to the
// entity type of its rows. The test fails when the Machine of a listed table is registered:
// remove the table from this list then.
func withoutMachineYet() map[string]entity.Type {
	return map[string]entity.Type{
		"artifact_registry_scans":            "artifact_registry_scan",
		"artifact_revisions":                 "artifact_revision",
		"container_registries":               entity.ContainerRegistryKind{}.Type(),
		"container_registry_namespace_scans": "container_registry_namespace_scan",
		"container_registry_namespaces":      entity.ContainerRegistryNamespaceKind{}.Type(),
		"credentials":                        entity.CredentialKind{}.Type(),
		"deployments":                        entity.DeploymentKind{}.Type(),
		"images":                             entity.ImageKind{}.Type(),
		"networks":                           entity.NetworkKind{}.Type(),
		"sessions":                           entity.SessionKind{}.Type(),
		"vfolders":                           entity.VFolderKind{}.Type(),
		"projects":                           entity.ProjectKind{}.Type(),
		"users":                              entity.UserKind{}.Type(),
	}
}

func TestEveryTableWithALifecycleHasARegisteredMachine(t *testing.T) {
	pool := dbtest.New(t)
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
	var want []entity.Type
	seen := map[string]bool{}
	for rows.Next() {
		var table string
		if err := rows.Scan(&table); err != nil {
			t.Fatal(err)
		}
		seen[table] = true
		if typ, listed := withoutMachineYet()[table]; listed {
			if slices.Contains(registered, typ) {
				t.Fatalf("the table %s has a registered Machine: remove it from withoutMachineYet and add it to tableTypes", table)
			}
			continue
		}
		typ, ok := tableTypes()[table]
		if !ok {
			t.Fatalf("the table %s has state and desired_state: register its Machine in registerMachines and add it to tableTypes, or list it in withoutMachineYet", table)
		}
		want = append(want, typ)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	for table := range withoutMachineYet() {
		if !seen[table] {
			t.Fatalf("withoutMachineYet lists %s, which has no state and desired_state: remove it", table)
		}
	}
	slices.Sort(want)
	if !slices.Equal(registered, want) {
		t.Fatalf("registered Machines = %v, want one for each table with a lifecycle and a Machine: %v", registered, want)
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
	pool := dbtest.New(t)
	c, err := app.Options{
		Postgres: db.Options{URL: dbtest.URL(t, pool)},
		Holder:   "holder",
		Machine:  reconcile.Options{PollInterval: time.Hour},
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
