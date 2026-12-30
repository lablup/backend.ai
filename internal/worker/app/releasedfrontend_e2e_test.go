package app_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressid "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/reconcile"
	workerreleasedfrontend "github.com/lablup/backend.ai/internal/store/worker/releasedfrontend"
	"github.com/lablup/backend.ai/internal/worker/environment"
	releasedfrontendjob "github.com/lablup/backend.ai/internal/worker/periodic/releasedfrontend"
)

// releasedEnv runs the job on a test database with the fake routes.
type releasedEnv struct {
	t       *testing.T
	pool    *pgxpool.Pool
	store   *workerreleasedfrontend.Store
	cluster *environment.FakeEnvironment
	// refused is the frontend whose routes cannot be deleted.
	refused ingressid.FrontendID
	// failRemove fails the next removal, as a worker that dies after the routes are deleted.
	failRemove bool
}

// newReleasedEnv builds the job on a test database; the test is skipped under -short.
func newReleasedEnv(t *testing.T) *releasedEnv {
	t.Helper()
	pool := dbtest.New(t)
	store, err := workerreleasedfrontend.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	return &releasedEnv{t: t, pool: pool, store: store, cluster: environment.NewFakeEnvironment("default")}
}

func (e *releasedEnv) DeleteAppRoute(ctx context.Context, _ *entity.ExecutionEnvironmentID, id ingressid.FrontendID) error {
	if id == e.refused {
		return errors.New("no answer")
	}
	return e.cluster.AppAddress.DeleteAppRoute(ctx, id)
}

func (e *releasedEnv) Loaded() bool { return true }

func (e *releasedEnv) Due(ctx context.Context, grace time.Duration, limit int) ([]ingressfrontend.Released, error) {
	return e.store.Due(ctx, grace, limit)
}

func (e *releasedEnv) Remove(ctx context.Context, id ingressid.FrontendID) error {
	if e.failRemove {
		e.failRemove = false
		return errors.New("the worker died")
	}
	return e.store.Remove(ctx, id)
}

func (e *releasedEnv) Defer(ctx context.Context, id ingressid.FrontendID) error {
	return e.store.Defer(ctx, id)
}

func (e *releasedEnv) job() *releasedfrontendjob.Job {
	e.t.Helper()
	job, err := releasedfrontendjob.New(releasedfrontendjob.Deps{Store: e, Routes: e, Runtimes: e, Clock: reconcile.SystemClock{}},
		releasedfrontendjob.Options{})
	if err != nil {
		e.t.Fatal(err)
	}
	return job
}

func (e *releasedEnv) pass() {
	e.t.Helper()
	if err := e.job().Once(e.t.Context()); err != nil {
		e.t.Fatal(err)
	}
}

func (e *releasedEnv) id(query string, args ...any) (id uuid.UUID) {
	e.t.Helper()
	if err := e.pool.QueryRow(e.t.Context(), query, args...).Scan(&id); err != nil {
		e.t.Fatal(err)
	}
	return id
}

func (e *releasedEnv) exec(query string, args ...any) {
	e.t.Helper()
	if _, err := e.pool.Exec(e.t.Context(), query, args...); err != nil {
		e.t.Fatal(err)
	}
}

// backend adds the ingress, its node and its backend of a session.
func (e *releasedEnv) backend() uuid.UUID {
	e.t.Helper()
	target := uuid.Must(uuid.NewV7())
	e.exec(`INSERT INTO virtual_entities (entity_type, entity_id) VALUES ('session', $1)`, target)
	ingress := e.id(`INSERT INTO ingresses (entity_type, entity_id) VALUES ('session', $1) RETURNING id`, target)
	e.exec(`INSERT INTO virtual_entities (entity_type, entity_id) VALUES ('ingress', $1)`, ingress)
	return e.id(`INSERT INTO ingress_backends (entity_type, entity_id, app_name, ingress_id) VALUES ('session', $1, 'app', $2) RETURNING id`,
		target, ingress)
}

// frontend adds a frontend of the backend in the default group of purpose, in the state for two
// minutes, with its claims and both of its routes.
func (e *releasedEnv) frontend(backend uuid.UUID, purpose, state string) ingressid.FrontendID {
	e.t.Helper()
	id := uuid.Must(uuid.NewV7())
	e.exec(`WITH g AS (SELECT id FROM ingress_gateway_groups WHERE purpose = $3 AND is_default),
		f AS (INSERT INTO ingress_frontends (id, ingress_backend_id, ingress_gateway_group_id, subdomain, port, state, changed_at)
			SELECT $1::uuid, $2, id, $1::text, 443, $4, now() - interval '2 minutes' FROM g),
		s AS (INSERT INTO ingress_frontend_subdomains (ingress_gateway_group_id, subdomain, ingress_frontend_id) SELECT id, $1::text, $1::uuid FROM g)
		INSERT INTO ingress_frontend_ports (ingress_gateway_group_id, port, ingress_frontend_id) SELECT id, 443, $1::uuid FROM g`,
		id, backend, purpose, state)
	frontend := entity.NewFieldID[ingressid.Kind](id)
	route := entity.NewFieldID[ingressid.BackendKind](backend)
	for _, previous := range []bool{false, true} {
		reply, err := e.cluster.AppAddress.ApplyAppAddress(e.t.Context(), appaddress.Address{
			Frontend: frontend, Previous: previous, Hostname: "app.example.com", Backend: route,
			Backends: []appaddress.Backend{{ID: route}}, Groups: []appaddress.Group{{ID: uuid.Must(uuid.NewV7()), Weight: 100}},
		})
		if err != nil || reply.Rejected {
			e.t.Fatalf("apply the address: %+v, %v", reply, err)
		}
	}
	return frontend
}

// wantKept checks the row, the claims and both routes of the frontend.
func (e *releasedEnv) wantKept(frontend ingressid.FrontendID, kept bool, when string) {
	e.t.Helper()
	var rows int
	err := e.pool.QueryRow(e.t.Context(), `SELECT (SELECT count(*) FROM ingress_frontends WHERE id = $1)
		+ (SELECT count(*) FROM ingress_frontend_subdomains WHERE ingress_frontend_id = $1)
		+ (SELECT count(*) FROM ingress_frontend_ports WHERE ingress_frontend_id = $1)`, frontend.UUID()).Scan(&rows)
	if err != nil {
		e.t.Fatal(err)
	}
	if want := map[bool]int{true: 3}[kept]; rows != want {
		e.t.Fatalf("%s: %d rows of the frontend, want %d", when, rows, want)
	}
	_, current := e.cluster.AppAddress.Address(frontend)
	_, previous := e.cluster.AppAddress.PreviousAddress(frontend)
	if current != kept || previous != kept {
		e.t.Fatalf("%s: routes = %v, %v; want %v", when, current, previous, kept)
	}
}

// ingressRows counts the backend, its ingress and the node of the ingress.
func (e *releasedEnv) ingressRows(backend, ingress uuid.UUID) (n int) {
	e.t.Helper()
	err := e.pool.QueryRow(e.t.Context(), `SELECT (SELECT count(*) FROM ingress_backends WHERE id = $1)
		+ (SELECT count(*) FROM ingresses WHERE id = $2) + (SELECT count(*) FROM virtual_entities WHERE entity_id = $2)`,
		backend, ingress).Scan(&n)
	if err != nil {
		e.t.Fatal(err)
	}
	return n
}

func (e *releasedEnv) ingressOf(backend uuid.UUID) uuid.UUID {
	return e.id(`SELECT ingress_id FROM ingress_backends WHERE id = $1`, backend)
}

func TestTheAddressOfAReleasedFrontendIsClosedAndItsRowsGo(t *testing.T) {
	e := newReleasedEnv(t)
	shared, alone, other := e.backend(), e.backend(), e.backend()
	released := e.frontend(shared, "authenticated", "releasing")
	sibling := e.frontend(shared, "public", "applied")
	last := e.frontend(alone, "public", "releasing")
	live := e.frontend(other, "public", "failed")
	fresh := e.frontend(other, "authenticated", "releasing")
	e.exec(`UPDATE ingress_frontends SET changed_at = now() WHERE id = $1`, fresh.UUID())
	sharedIngress, aloneIngress := e.ingressOf(shared), e.ingressOf(alone)

	e.pass()

	e.wantKept(released, false, "released")
	e.wantKept(last, false, "released, the last of its backend")
	e.wantKept(sibling, true, "of the same backend")
	e.wantKept(live, true, "of another target")
	e.wantKept(fresh, true, "released just now")
	if n := e.ingressRows(shared, sharedIngress); n != 3 {
		t.Errorf("%d rows of the ingress with a frontend left, want 3", n)
	}
	if n := e.ingressRows(alone, aloneIngress); n != 0 {
		t.Errorf("%d rows of the ingress with no frontend, want none", n)
	}
	e.pass()
	if err := e.store.Remove(t.Context(), released); err != nil {
		t.Errorf("remove a removed frontend: %v", err)
	}
	if err := e.store.Remove(t.Context(), sibling); err != nil {
		t.Errorf("remove a live frontend: %v", err)
	}
	e.wantKept(sibling, true, "after a removal of a live frontend")
}

// A failed delete of the routes and a worker that dies between the delete and the removal both
// leave the rows, and the next pass finishes. A frontend whose routes cannot be deleted does not
// hold back the others.
func TestARemovalThatStoppedIsFinishedByALaterPass(t *testing.T) {
	e := newReleasedEnv(t)
	stuck := e.frontend(e.backend(), "public", "releasing")
	other := e.frontend(e.backend(), "public", "releasing")
	e.refused = stuck

	e.failRemove = true
	e.pass()
	e.wantKept(stuck, true, "its routes cannot be deleted")
	e.pass()
	e.wantKept(other, false, "after the next pass")
	e.wantKept(stuck, true, "its routes still cannot be deleted")

	e.refused = ingressid.FrontendID{}
	e.failRemove = true
	e.pass()
	var rows int
	if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM ingress_frontend_subdomains WHERE ingress_frontend_id = $1`, stuck.UUID()).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if _, route := e.cluster.AppAddress.Address(stuck); route || rows != 1 {
		t.Fatalf("route = %v, %d claims of the name; want the routes gone and the name held", route, rows)
	}
	e.pass()
	e.wantKept(stuck, false, "after the worker is back")
}

// Two workers that pass at once delete the same routes and rows.
func TestTwoPassesAtOnceRemoveTheSameFrontends(t *testing.T) {
	e := newReleasedEnv(t)
	released := e.frontend(e.backend(), "public", "releasing")
	live := e.frontend(e.backend(), "public", "applied")
	first, second := e.job(), e.job()
	done := make(chan error)
	go func() { done <- first.Once(t.Context()) }()
	err := second.Once(t.Context())
	if err := errors.Join(err, <-done); err != nil {
		t.Fatal(err)
	}
	e.wantKept(released, false, "released")
	e.wantKept(live, true, "of another target")
}

// releasedRoutes records where the routes of each released frontend are deleted.
type releasedRoutes map[uuid.UUID]uuid.UUID

func (r releasedRoutes) DeleteAppRoute(_ context.Context, env *entity.ExecutionEnvironmentID, id ingressid.FrontendID) error {
	var at uuid.UUID
	if env != nil {
		at = env.UUID()
	}
	r[id.UUID()] = at
	return nil
}

func (releasedRoutes) Loaded() bool { return true }

// The deployment Machine does not write a releasing frontend, and its routes are deleted in the
// environment of the resource group of the deployment.
func TestAReleasedFrontendOfADeploymentIsNotWrittenAndIsClosedInItsEnvironment(t *testing.T) {
	a := newAddressed(t)
	frontend, group := a.publish("public", "apps.example.com")
	a.ingressGateway(group)
	a.exec(`UPDATE ingress_frontends SET state = 'releasing', changed_at = now() - interval '2 minutes' WHERE id = $1`, frontend)
	a.pass()
	if n := a.calls(frontend); n != 0 {
		t.Fatalf("%d writes of a releasing frontend", n)
	}
	store, err := workerreleasedfrontend.New(a.pool)
	if err != nil {
		t.Fatal(err)
	}
	routes := releasedRoutes{}
	job, err := releasedfrontendjob.New(releasedfrontendjob.Deps{Store: store, Routes: routes, Runtimes: routes, Clock: reconcile.SystemClock{}},
		releasedfrontendjob.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := job.Once(a.ctx); err != nil {
		t.Fatal(err)
	}
	if got, ok := routes[frontend]; !ok || got != a.cluster {
		t.Fatalf("routes deleted in %s, %v; want %s", got, ok, a.cluster)
	}
}
