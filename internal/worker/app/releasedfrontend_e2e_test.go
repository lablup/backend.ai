package app_test

import (
	"context"
	"errors"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressid "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/reconcile"
	"github.com/lablup/backend.ai/internal/runtime/fake"
	workerreleasedfrontend "github.com/lablup/backend.ai/internal/store/worker/releasedfrontend"
	"github.com/lablup/backend.ai/internal/worker/environment"
	releasedfrontendjob "github.com/lablup/backend.ai/internal/worker/periodic/releasedfrontend"
)

// writeAddress applies the endpoints of the address and then its route, as the worker does.
func writeAddress(ctx context.Context, apps *fake.AppAddresses, address appaddress.Address) (appaddress.Reply, error) {
	for _, endpoint := range address.Endpoints() {
		if reply, err := apps.ApplyEndpoint(ctx, endpoint); err != nil || reply.Rejected {
			return reply, err
		}
	}
	return apps.ApplyRoute(ctx, address.Route())
}

// workerContext is the context of a job of the worker, which names its actor.
func workerContext(t *testing.T) context.Context {
	return requestctx.WithActor(t.Context(), requestctx.WorkerActor())
}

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
	// woken counts the wake-ups of the deployment Machine.
	woken int
	// batch is Options.Batch of the job, zero for the default.
	batch int
}

func (e *releasedEnv) Notify(entity.Type) { e.woken++ }

// newReleasedEnv builds the job on a test database; the test is skipped under -short.
func newReleasedEnv(t *testing.T) *releasedEnv {
	t.Helper()
	pool := migrationtest.New(t)
	e := &releasedEnv{t: t, pool: pool, cluster: environment.NewFakeEnvironment("default")}
	store, err := workerreleasedfrontend.New(pool, e)
	if err != nil {
		t.Fatal(err)
	}
	e.store = store
	return e
}

func (e *releasedEnv) DeleteRoute(ctx context.Context, _ *entity.ExecutionEnvironmentID, route appaddress.RouteKey) error {
	if route.Frontend == e.refused {
		return errors.New("no answer")
	}
	return e.cluster.AppAddress.DeleteRoute(ctx, route)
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

func (e *releasedEnv) DueGroups(ctx context.Context, grace time.Duration, limit int) ([]ingressfrontend.EndedGroup, error) {
	return e.store.DueGroups(ctx, grace, limit)
}

func (e *releasedEnv) RecordGroup(ctx context.Context, group ingressfrontend.EndedGroup, deleted bool) error {
	return e.store.RecordGroup(ctx, group, deleted)
}

func (e *releasedEnv) DeleteEndpoint(ctx context.Context, _ *entity.ExecutionEnvironmentID, target appaddress.EndpointTarget) error {
	return e.cluster.AppAddress.DeleteEndpoint(ctx, target)
}

func (e *releasedEnv) DueSessions(ctx context.Context, grace time.Duration, limit int) ([]ingressfrontend.EndedSession, error) {
	return e.store.DueSessions(ctx, grace, limit)
}

func (e *releasedEnv) RecordSession(ctx context.Context, session ingressfrontend.EndedSession, deleted bool) error {
	return e.store.RecordSession(ctx, session, deleted)
}

func (e *releasedEnv) job() *releasedfrontendjob.Job {
	e.t.Helper()
	job, err := releasedfrontendjob.New(releasedfrontendjob.Deps{Store: e, Routes: e, Runtimes: e, Clock: reconcile.SystemClock{}},
		releasedfrontendjob.Options{Batch: e.batch})
	if err != nil {
		e.t.Fatal(err)
	}
	return job
}

func (e *releasedEnv) pass() {
	e.t.Helper()
	if err := e.job().Once(workerContext(e.t)); err != nil {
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
	return e.backendOf("session", e.target("session"), "app")
}

// target adds the node of a session or a deployment.
func (e *releasedEnv) target(typ string) uuid.UUID {
	e.t.Helper()
	id := uuid.Must(uuid.NewV7())
	e.exec(`INSERT INTO virtual_entities (entity_type, entity_id) VALUES ($1, $2)`, typ, id)
	return id
}

// backendOf adds the ingress, its node and its backend of an app of a session.
func (e *releasedEnv) backendOf(typ string, target uuid.UUID, app string) uuid.UUID {
	e.t.Helper()
	ingress := e.id(`INSERT INTO ingresses (entity_type, entity_id) VALUES ($1, $2) RETURNING id`, typ, target)
	e.exec(`INSERT INTO virtual_entities (entity_type, entity_id) VALUES ('ingress', $1)`, ingress)
	return e.id(`INSERT INTO ingress_backends (entity_type, entity_id, app_name, ingress_id) VALUES ($1, $2, $3, $4) RETURNING id`,
		typ, target, app, ingress)
}

// backendOfPort adds the ingress, its node and its backend of a port of the deployment.
func (e *releasedEnv) backendOfPort(deployment uuid.UUID, port int) uuid.UUID {
	e.t.Helper()
	ingress := e.id(`INSERT INTO ingresses (entity_type, entity_id) VALUES ('deployment', $1) RETURNING id`, deployment)
	e.exec(`INSERT INTO virtual_entities (entity_type, entity_id) VALUES ('ingress', $1)`, ingress)
	return e.id(`INSERT INTO ingress_backends (entity_type, entity_id, port, ingress_id) VALUES ('deployment', $1, $2, $3) RETURNING id`,
		deployment, port, ingress)
}

// frontend adds a frontend of the backend in the default group of purpose, in the state for two
// minutes, with its claims and both of its routes.
func (e *releasedEnv) frontend(backend uuid.UUID, purpose, state string) ingressid.FrontendID {
	e.t.Helper()
	id := uuid.Must(uuid.NewV7())
	e.exec(`WITH g AS (SELECT id FROM ingress_gateway_groups WHERE purpose = $3 AND is_default),
		f AS (INSERT INTO ingress_frontends (id, ingress_id, ingress_gateway_group_id, subdomain, port, state, changed_at)
			SELECT $1::uuid, (SELECT ingress_id FROM ingress_backends WHERE id = $2), id, $1::text, 443, $4, now() - interval '2 minutes' FROM g),
		s AS (INSERT INTO ingress_frontend_subdomains (ingress_gateway_group_id, subdomain, ingress_frontend_id) SELECT id, $1::text, $1::uuid FROM g)
		INSERT INTO ingress_frontend_ports (ingress_gateway_group_id, port, ingress_frontend_id) SELECT id, 443, $1::uuid FROM g`,
		id, backend, purpose, state)
	frontend := entity.NewFieldID[ingressid.Kind](id)
	route := entity.NewFieldID[ingressid.BackendKind](backend)
	for _, previous := range []bool{false, true} {
		reply, err := writeAddress(e.t.Context(), e.cluster.AppAddress, appaddress.Address{
			Frontend: frontend, Previous: previous, Gateway: appaddress.Gateway{Name: "apps", Port: 443},
			Hostname: "app.example.com", Backend: route,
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
	t.Parallel()
	e := newReleasedEnv(t)
	shared, alone, other := e.backend(), e.backend(), e.backend()
	released := e.frontend(shared, "authenticated", "releasing")
	sibling := e.frontend(shared, "public", "applied")
	last := e.frontend(alone, "public", "releasing")
	live := e.frontend(other, "public", "failed")
	fresh := e.frontend(other, "authenticated", "releasing")
	e.exec(`UPDATE ingress_frontends SET changed_at = now() WHERE id = $1`, fresh.UUID())
	sharedIngress, aloneIngress := e.ingressOf(shared), e.ingressOf(alone)
	for _, ingress := range []uuid.UUID{sharedIngress, aloneIngress} {
		e.exec(`INSERT INTO ingress_access_tokens (ingress_id, token_hash, expires_at) VALUES ($1, sha256('t'), now() + interval '1 day')`, ingress)
	}

	e.pass()

	e.wantKept(released, false, "released")
	e.wantKept(last, false, "released, the last of its backend")
	e.wantKept(sibling, true, "of the same backend")
	e.wantKept(live, true, "of another target")
	e.wantKept(fresh, true, "released just now")
	if n := e.ingressRows(shared, sharedIngress); n != 3 {
		t.Errorf("%d rows of the ingress with a frontend left, want 3", n)
	}
	// The ingress of an app of a session that has not ended stays with no address.
	if n := e.ingressRows(alone, aloneIngress); n != 3 {
		t.Errorf("%d rows of the ingress with no frontend, want 3", n)
	}
	if got := e.id(`SELECT ingress_id FROM ingress_access_tokens WHERE ingress_id = $1`, aloneIngress); got != aloneIngress {
		t.Errorf("the token is of %s, want %s", got, aloneIngress)
	}
	e.pass()
	if err := e.store.Remove(workerContext(t), released); err != nil {
		t.Errorf("remove a removed frontend: %v", err)
	}
	if err := e.store.Remove(workerContext(t), sibling); err != nil {
		t.Errorf("remove a live frontend: %v", err)
	}
	e.wantKept(sibling, true, "after a removal of a live frontend")
}

// The ingress left with no address goes with its tokens when its deletion is wanted or its
// session or deployment has ended.
func TestTheLastAddressOfAnEndedTargetOrAPurgedIngressTakesTheIngress(t *testing.T) {
	t.Parallel()
	e := newReleasedEnv(t)
	wanted := e.backend()
	e.exec(`UPDATE ingresses SET desired_state = 'purged' WHERE id = $1`, e.ingressOf(wanted))
	session, deployment := e.target("session"), e.target("deployment")
	err := pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		if _, err := tx.Exec(t.Context(), `INSERT INTO sessions (id, name, session_type, tier, cluster_size, resource_group_id, project_id, state, agent_selection_policy, handler_options, desired_state, state_changed_at, updated_at, terminated_at)
			VALUES ($1, 's', 'interactive', 0, 1, gen_random_uuid(), gen_random_uuid(), 'terminated', 'strict', '{}', 'terminated', now(), now(), now())`, session); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), `INSERT INTO deployments (id, name, owner_id, project_id, domain_id, resource_group_id, state, desired_state, state_changed_at, updated_at, replica_count, terminated_at)
			VALUES ($1, 'd', gen_random_uuid(), gen_random_uuid(), gen_random_uuid(), gen_random_uuid(), 'terminated', 'terminated', now(), now(), 1, now())`, deployment)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	backends := []uuid.UUID{wanted, e.backendOf("session", session, "app"), e.backendOfPort(deployment, 8000)}
	ingresses := make([]uuid.UUID, len(backends))
	for i, backend := range backends {
		ingresses[i] = e.ingressOf(backend)
		e.exec(`INSERT INTO ingress_access_tokens (ingress_id, token_hash, expires_at) VALUES ($1, sha256('t'), now() + interval '1 day')`, ingresses[i])
		e.frontend(backend, "public", "releasing")
	}

	e.pass()

	for i, backend := range backends {
		if n := e.ingressRows(backend, ingresses[i]); n != 0 {
			t.Errorf("ingress %d: %d rows left, want none", i, n)
		}
	}
	e.exec(`DO $$ BEGIN IF EXISTS (SELECT 1 FROM ingress_access_tokens) THEN RAISE EXCEPTION 'a token is left'; END IF; END $$`)
}

// A failed delete of the routes and a worker that dies between the delete and the removal both
// leave the rows, and the next pass finishes. A frontend whose routes cannot be deleted does not
// hold back the others.
func TestARemovalThatStoppedIsFinishedByALaterPass(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
	e := newReleasedEnv(t)
	released := e.frontend(e.backend(), "public", "releasing")
	live := e.frontend(e.backend(), "public", "applied")
	first, second := e.job(), e.job()
	done := make(chan error)
	go func() { done <- first.Once(workerContext(t)) }()
	err := second.Once(workerContext(t))
	if err := errors.Join(err, <-done); err != nil {
		t.Fatal(err)
	}
	e.wantKept(released, false, "released")
	e.wantKept(live, true, "of another target")
}

// releasedRoutes records where the routes of each released frontend are deleted.
type releasedRoutes map[uuid.UUID]uuid.UUID

func (r releasedRoutes) DeleteRoute(_ context.Context, env *entity.ExecutionEnvironmentID, route appaddress.RouteKey) error {
	var at uuid.UUID
	if env != nil {
		at = env.UUID()
	}
	r[route.Frontend.UUID()] = at
	return nil
}

func (releasedRoutes) DeleteEndpoint(context.Context, *entity.ExecutionEnvironmentID, appaddress.EndpointTarget) error {
	return nil
}

func (releasedRoutes) Loaded() bool { return true }

// The deployment Machine does not write a releasing frontend, and its routes are deleted in the
// environment of the resource group of the deployment.
func TestAReleasedFrontendOfADeploymentIsNotWrittenAndIsClosedInItsEnvironment(t *testing.T) {
	t.Parallel()
	a := newAddressed(t)
	frontend, group := a.publish("public", "apps.example.com")
	a.ingressGateway(group)
	a.exec(`UPDATE ingress_frontends SET state = 'releasing', changed_at = now() - interval '2 minutes' WHERE id = $1`, frontend)
	a.pass()
	if n := a.calls(frontend); n != 0 {
		t.Fatalf("%d writes of a releasing frontend", n)
	}
	store, err := workerreleasedfrontend.New(a.pool, releasedWaker{})
	if err != nil {
		t.Fatal(err)
	}
	routes := releasedRoutes{}
	job, err := releasedfrontendjob.New(releasedfrontendjob.Deps{Store: store, Routes: routes, Runtimes: routes, Clock: reconcile.SystemClock{}},
		releasedfrontendjob.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := job.Once(workerContext(a.t)); err != nil {
		t.Fatal(err)
	}
	if got, ok := routes[frontend]; !ok || got != a.cluster {
		t.Fatalf("routes deleted in %s, %v; want %s", got, ok, a.cluster)
	}
}

// A deployment that lost a backend with its ingress has its other frontends written again, so that
// the Services stop naming it. One that kept the backend has nothing to write.
func TestARemovedBackendPendsTheOtherFrontendsOfItsDeployment(t *testing.T) {
	t.Parallel()
	e := newReleasedEnv(t)
	dep := e.target("deployment")
	lost, kept := e.backendOfPort(dep, 8000), e.backendOfPort(dep, 8001)
	bare := e.backendOfPort(dep, 8002)
	e.exec(`UPDATE ingresses SET desired_state = 'purged' WHERE id = $1`, e.ingressOf(lost))
	other := e.frontend(kept, "public", "applied")
	state := func() (out string) {
		if err := e.pool.QueryRow(t.Context(), `SELECT state FROM ingress_frontends WHERE id = $1`, other.UUID()).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	shared := e.frontend(kept, "authenticated", "releasing")
	e.refused = shared
	e.frontend(bare, "public", "releasing")
	e.pass()
	if state() != "applied" || e.woken != 0 {
		t.Fatalf("state = %s, %d wake-ups with the ingress kept; want applied and none", state(), e.woken)
	}

	e.frontend(lost, "public", "releasing")
	e.pass()
	if state() != "pending" || e.woken != 1 {
		t.Fatalf("state = %s, %d wake-ups after the backend went; want pending and one", state(), e.woken)
	}

	e.exec(`UPDATE ingress_frontends SET state = 'applied' WHERE id = $1`, other.UUID())
	e.refused = ingressid.FrontendID{}
	e.pass()
	e.wantKept(shared, false, "released")
	if state() != "applied" || e.woken != 1 {
		t.Fatalf("state = %s, %d wake-ups with the backend left; want applied and one", state(), e.woken)
	}
}

// A frontend that cannot be removed goes behind the others, so a pass of one reaches them.
func TestAFailedFrontendGoesBehindTheOthers(t *testing.T) {
	t.Parallel()
	e := newReleasedEnv(t)
	stuck := e.frontend(e.backend(), "public", "releasing")
	other := e.frontend(e.backend(), "public", "releasing")
	e.refused, e.batch = stuck, 1
	e.pass()
	e.wantKept(other, true, "behind the first of the pass")
	e.pass()
	e.wantKept(other, false, "after the failed one went back")
	e.wantKept(stuck, true, "its routes cannot be deleted")
}

// A frontend of a session with no execution environment in a worker with no default one has no
// route, and its row goes.
func TestAReleasedFrontendWithNoEnvironmentAndNoDefaultIsRemoved(t *testing.T) {
	t.Parallel()
	e := newReleasedEnv(t)
	released := e.frontend(e.backend(), "public", "releasing")
	reg, err := environment.NewRegistry(environment.Options{Concurrency: 1}, nil, environment.FakeFactory{})
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.Sync(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	job, err := releasedfrontendjob.New(releasedfrontendjob.Deps{
		Store: e.store, Routes: environment.NewAppAddressRouter(reg), Runtimes: reg, Clock: reconcile.SystemClock{},
	}, releasedfrontendjob.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := job.Once(workerContext(t)); err != nil {
		t.Fatal(err)
	}
	var rows int
	if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM ingress_frontends WHERE id = $1`, released.UUID()).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 0 {
		t.Fatal("the frontend is left")
	}
}

// releasedPass is a pass of fixed frontends in which the environment silent does not answer.
type releasedPass struct {
	due                      []ingressfrontend.Released
	silent                   entity.ExecutionEnvironmentID
	asked, removed, deferred []ingressid.FrontendID

	groups []ingressfrontend.EndedGroup
	// serviceAsked and recorded are the groups asked of the cluster and the result recorded.
	serviceAsked []uuid.UUID
	recorded     map[uuid.UUID]bool

	sessions []ingressfrontend.EndedSession
	// refusedSession is the session whose Service cannot be deleted.
	refusedSession   entity.SessionID
	recordedSessions map[entity.SessionID]bool
}

func (p *releasedPass) DueSessions(context.Context, time.Duration, int) ([]ingressfrontend.EndedSession, error) {
	return p.sessions, nil
}

func (p *releasedPass) RecordSession(_ context.Context, session ingressfrontend.EndedSession, deleted bool) error {
	if p.recordedSessions == nil {
		p.recordedSessions = map[entity.SessionID]bool{}
	}
	p.recordedSessions[session.ID] = deleted
	return nil
}

func (p *releasedPass) DueGroups(context.Context, time.Duration, int) ([]ingressfrontend.EndedGroup, error) {
	return p.groups, nil
}

func (p *releasedPass) RecordGroup(_ context.Context, group ingressfrontend.EndedGroup, deleted bool) error {
	if p.recorded == nil {
		p.recorded = map[uuid.UUID]bool{}
	}
	p.recorded[group.ID] = deleted
	return nil
}

// DeleteEndpoint is DeleteRoute for Services, and fails the one of the refused session.
func (p *releasedPass) DeleteEndpoint(ctx context.Context, env *entity.ExecutionEnvironmentID, target appaddress.EndpointTarget) error {
	if s := target.Session; s != nil {
		p.serviceAsked = append(p.serviceAsked, s.Session.UUID())
		if s.Session == p.refusedSession {
			return errors.New("refused")
		}
	} else {
		p.serviceAsked = append(p.serviceAsked, target.Group.UUID())
	}
	if *env != p.silent {
		return nil
	}
	<-ctx.Done()
	return ctx.Err()
}

func (p *releasedPass) Due(context.Context, time.Duration, int) ([]ingressfrontend.Released, error) {
	return p.due, nil
}

func (p *releasedPass) Remove(_ context.Context, id ingressid.FrontendID) error {
	p.removed = append(p.removed, id)
	return nil
}

func (p *releasedPass) Defer(_ context.Context, id ingressid.FrontendID) error {
	p.deferred = append(p.deferred, id)
	return nil
}

// DeleteRoute returns when the time of the request ran out for the silent environment. A frontend
// is asked at the route of its previous address, which is deleted first.
func (p *releasedPass) DeleteRoute(ctx context.Context, env *entity.ExecutionEnvironmentID, route appaddress.RouteKey) error {
	if route.Previous {
		p.asked = append(p.asked, route.Frontend)
	}
	if *env != p.silent {
		return nil
	}
	<-ctx.Done()
	return ctx.Err()
}

func (*releasedPass) Loaded() bool { return true }

func TestAnEnvironmentThatDoesNotAnswerIsAskedOnceAPassForReleasedFrontends(t *testing.T) {
	t.Parallel()
	silent := entity.NewID[entity.ExecutionEnvironmentKind](uuid.Must(uuid.NewV7()))
	answering := entity.NewID[entity.ExecutionEnvironmentKind](uuid.Must(uuid.NewV7()))
	released := func(env *entity.ExecutionEnvironmentID) ingressfrontend.Released {
		return ingressfrontend.Released{Frontend: entity.NewFieldID[ingressid.Kind](uuid.Must(uuid.NewV7())), EnvironmentID: env}
	}
	first, second, third := released(&silent), released(&silent), released(&answering)
	p := &releasedPass{due: []ingressfrontend.Released{first, second, third}, silent: silent}
	// The time of a request is over as soon as it starts, so nothing waits.
	job, err := releasedfrontendjob.New(releasedfrontendjob.Deps{Store: p, Routes: p, Runtimes: p, Clock: reconcile.SystemClock{}},
		releasedfrontendjob.Options{CallTimeout: time.Nanosecond})
	if err != nil {
		t.Fatal(err)
	}
	if err := job.Once(workerContext(t)); err != nil {
		t.Fatal(err)
	}
	if want := []ingressid.FrontendID{first.Frontend, third.Frontend}; !slices.Equal(p.asked, want) {
		t.Errorf("asked = %v, want %v", p.asked, want)
	}
	if want := []ingressid.FrontendID{third.Frontend}; !slices.Equal(p.removed, want) {
		t.Errorf("removed = %v, want %v", p.removed, want)
	}
	if want := []ingressid.FrontendID{first.Frontend, second.Frontend}; !slices.Equal(p.deferred, want) {
		t.Errorf("deferred = %v, want %v", p.deferred, want)
	}
}

// A silent environment is asked once a pass for Services too, and the others are recorded as
// not deleted.
func TestAnEnvironmentThatDoesNotAnswerIsAskedOnceAPassForServices(t *testing.T) {
	t.Parallel()
	silent := entity.NewID[entity.ExecutionEnvironmentKind](uuid.Must(uuid.NewV7()))
	answering := entity.NewID[entity.ExecutionEnvironmentKind](uuid.Must(uuid.NewV7()))
	group := func(env *entity.ExecutionEnvironmentID) ingressfrontend.EndedGroup {
		return ingressfrontend.EndedGroup{ID: uuid.Must(uuid.NewV7()), EnvironmentID: env}
	}
	first, second, third := group(&silent), group(&silent), group(&answering)
	p := &releasedPass{groups: []ingressfrontend.EndedGroup{first, second, third}, silent: silent}
	job, err := releasedfrontendjob.New(releasedfrontendjob.Deps{Store: p, Routes: p, Runtimes: p, Clock: reconcile.SystemClock{}},
		releasedfrontendjob.Options{CallTimeout: time.Nanosecond})
	if err != nil {
		t.Fatal(err)
	}
	if err := job.Once(workerContext(t)); err != nil {
		t.Fatal(err)
	}
	if want := []uuid.UUID{first.ID, third.ID}; !slices.Equal(p.serviceAsked, want) {
		t.Errorf("asked = %v, want %v", p.serviceAsked, want)
	}
	if want := (map[uuid.UUID]bool{first.ID: false, second.ID: false, third.ID: true}); !maps.Equal(p.recorded, want) {
		t.Errorf("recorded = %v, want %v", p.recorded, want)
	}
}

// The Service of one session that cannot be deleted does not hold back the others, and an
// environment that does not answer is asked once a pass for the Services of sessions too.
func TestASessionServiceThatCannotBeDeletedDoesNotHoldBackTheOthers(t *testing.T) {
	t.Parallel()
	silent := entity.NewID[entity.ExecutionEnvironmentKind](uuid.Must(uuid.NewV7()))
	answering := entity.NewID[entity.ExecutionEnvironmentKind](uuid.Must(uuid.NewV7()))
	ended := func(env *entity.ExecutionEnvironmentID) ingressfrontend.EndedSession {
		return ingressfrontend.EndedSession{ID: entity.NewID[entity.SessionKind](uuid.Must(uuid.NewV7())), EnvironmentID: env}
	}
	pass := func(p *releasedPass, timeout time.Duration) {
		t.Helper()
		job, err := releasedfrontendjob.New(releasedfrontendjob.Deps{Store: p, Routes: p, Runtimes: p, Clock: reconcile.SystemClock{}},
			releasedfrontendjob.Options{CallTimeout: timeout})
		if err != nil {
			t.Fatal(err)
		}
		if err := job.Once(workerContext(t)); err != nil {
			t.Fatal(err)
		}
	}
	check := func(p *releasedPass, asked []ingressfrontend.EndedSession, deleted map[entity.SessionID]bool) {
		t.Helper()
		ids := make([]uuid.UUID, len(asked))
		for i, s := range asked {
			ids[i] = s.ID.UUID()
		}
		if !slices.Equal(p.serviceAsked, ids) {
			t.Errorf("asked = %v, want %v", p.serviceAsked, ids)
		}
		if !maps.Equal(p.recordedSessions, deleted) {
			t.Errorf("recorded = %v, want %v", p.recordedSessions, deleted)
		}
	}

	refused, other := ended(&answering), ended(&answering)
	p := &releasedPass{sessions: []ingressfrontend.EndedSession{refused, other}, silent: silent, refusedSession: refused.ID}
	pass(p, 0)
	check(p, p.sessions, map[entity.SessionID]bool{refused.ID: false, other.ID: true})

	first, second, third := ended(&silent), ended(&silent), ended(&answering)
	p = &releasedPass{sessions: []ingressfrontend.EndedSession{first, second, third}, silent: silent}
	// The time of a request is over as soon as it starts, so nothing waits.
	pass(p, time.Nanosecond)
	check(p, []ingressfrontend.EndedSession{first, third}, map[entity.SessionID]bool{first.ID: false, second.ID: false, third.ID: true})
}

// releasedWaker ignores the wake-ups.
type releasedWaker struct{}

func (releasedWaker) Notify(entity.Type) {}
