//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/api/middleware"
	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	managerapp "github.com/lablup/backend.ai/internal/manager/app"
	"github.com/lablup/backend.ai/internal/reconcile"
	"github.com/lablup/backend.ai/internal/store/common/db"
	workerapp "github.com/lablup/backend.ai/internal/worker/app"
)

// These tests run the manager and the worker in this process on a test database
// (TEST_DATABASE_URL, migrationtest.New), not on INTEGRATION_ENDPOINT.

const (
	// waitFor bounds the wait for the worker to act; the poll of the worker is an hour, so
	// only a wake-up or a lease check makes it act in time.
	waitFor = 30 * time.Second
	// testLeaseTTL keeps the takeover after a stop within waitFor.
	testLeaseTTL = 3 * time.Second
	// checkEvery is the gap between two checks of waitUntil.
	checkEvery = 50 * time.Millisecond
	// stopWithin bounds the stop of a server at the end of a test.
	stopWithin = 10 * time.Second
)

func startWorker(t *testing.T, pool *pgxpool.Pool, holder string) *workerapp.Worker {
	t.Helper()
	c, err := workerapp.Options{
		Postgres: db.Options{URL: dbtest.URL(t, pool)},
		Holder:   holder,
		LeaseTTL: testLeaseTTL,
		Machine:  reconcile.Options{PollInterval: time.Hour},
	}.Complete()
	if err != nil {
		t.Fatal(err)
	}
	w, err := workerapp.New(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), stopWithin)
		defer cancel()
		if err := w.Stop(ctx); err != nil {
			t.Errorf("stop %s: %v", holder, err)
		}
	})
	if err := w.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	return w
}

// managerAuth makes every request a superadmin.
type managerAuth struct{ admin entity.UserID }

func (a managerAuth) Authenticate(r *http.Request) (requestctx.ActorUser, error) {
	if r.Header.Get("Authorization") != "Bearer admin" {
		return requestctx.ActorUser{}, errcode.NewSystem("auth", "authenticate", errcode.Unauthorized).WithMsg("unknown token")
	}
	return requestctx.ActorUser{ID: a.admin, Role: rbac.Superadmin}, nil
}

// startManager runs the manager on the database of pool and returns the URL of its
// domains.
func startManager(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	return startManagerWith(t, pool, managerAuth{admin: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))}) + "/domains"
}

// startManagerWith runs the manager on the database of pool with the authenticator and returns
// the URL of its v2 API.
func startManagerWith(t *testing.T, pool *pgxpool.Pool, auth middleware.Authenticator) string {
	t.Helper()
	c, err := managerapp.Options{
		ListenAddr:    "127.0.0.1:0",
		Postgres:      db.Options{URL: dbtest.URL(t, pool)},
		Authenticator: auth,
	}.Complete()
	if err != nil {
		t.Fatal(err)
	}
	s, err := managerapp.New(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), stopWithin)
		defer cancel()
		if err := s.Stop(ctx); err != nil {
			t.Errorf("stop the manager: %v", err)
		}
	})
	if err := s.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	return "http://" + s.Addr().String() + "/api/v2"
}

// call sends a request as the superadmin and returns the status and the body.
func call(t *testing.T, method, url, body string) (int, map[string]any) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer admin")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("body %q is not JSON: %v", raw, err)
		}
	}
	return resp.StatusCode, out
}

// requestPurge soft deletes a new domain through the API and requests its purge. It returns
// the URL of the domain. seed makes the domain, with no child: a domain create of the API makes
// a model-store project.
func requestPurge(t *testing.T, pool *pgxpool.Pool, domains, name string) string {
	t.Helper()
	one := domains + "/" + seed.NewDomain(t, pool, seed.Domain{Name: name}).UUID().String()
	if status, body := call(t, http.MethodPost, one+"/delete", ""); status != http.StatusOK {
		t.Fatalf("soft delete %s: %d %v", name, status, body)
	}
	if status, body := call(t, http.MethodPost, one+"/purge", ""); status != http.StatusAccepted {
		t.Fatalf("purge %s: %d %v", name, status, body)
	}
	return one
}

// waitUntil checks cond until it holds or timeout passes.
func waitUntil(t *testing.T, what string, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("%s did not happen within %s", what, timeout)
		}
		select {
		case <-t.Context().Done():
			t.Fatal(t.Context().Err())
		case <-time.After(checkEvery):
		}
	}
}

func gone(t *testing.T, one string) func() bool {
	return func() bool {
		status, _ := call(t, http.MethodGet, one, "")
		return status == http.StatusNotFound
	}
}

// leaseHolder returns the holder of the lease of the domain while it has not expired.
func leaseHolder(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	var holder string
	err := pool.QueryRow(t.Context(), `SELECT COALESCE(max(holder), '') FROM leases WHERE name = 'domain' AND expires_at > now()`).Scan(&holder)
	if err != nil {
		t.Fatal(err)
	}
	return holder
}

func TestTheWorkerPurgesADomainOnTheWakeUpOfThePurgeRequest(t *testing.T) {
	pool := migrationtest.New(t)
	domains := startManager(t, pool)
	startWorker(t, pool, "worker-1")
	waitUntil(t, "the lease of the domain", waitFor, func() bool { return leaseHolder(t, pool) == "worker-1" })

	one := requestPurge(t, pool, domains, "gone")
	waitUntil(t, "the purge of the domain", waitFor, gone(t, one))
}

func TestAnotherWorkerTakesOverWhenTheHolderOfTheLeaseStops(t *testing.T) {
	pool := migrationtest.New(t)
	domains := startManager(t, pool)
	workers := map[string]*workerapp.Worker{
		"worker-1": startWorker(t, pool, "worker-1"),
		"worker-2": startWorker(t, pool, "worker-2"),
	}
	var first string
	waitUntil(t, "the lease of the domain", waitFor, func() bool { first = leaseHolder(t, pool); return first != "" })
	waitUntil(t, "the purge by "+first, waitFor, gone(t, requestPurge(t, pool, domains, "first")))

	if err := workers[first].Stop(t.Context()); err != nil {
		t.Fatalf("stop %s: %v", first, err)
	}
	var second string
	waitUntil(t, "the takeover of the lease", waitFor, func() bool { second = leaseHolder(t, pool); return second != "" && second != first })
	waitUntil(t, "the purge by "+second, waitFor, gone(t, requestPurge(t, pool, domains, "second")))
}
