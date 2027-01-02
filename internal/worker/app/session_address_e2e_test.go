package app_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/reconcile"
	"github.com/lablup/backend.ai/internal/runtime/fake"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
	workerreleased "github.com/lablup/backend.ai/internal/store/worker/releasedfrontend"
	workersession "github.com/lablup/backend.ai/internal/store/worker/session"
	"github.com/lablup/backend.ai/internal/worker/appwrite"
	sessionmachine "github.com/lablup/backend.ai/internal/worker/machines/session"
)

// acceptingAddresses is the fake runtime of app addresses whose cluster accepts every route,
// unless hold is set. asked, when set, is called before each write, and its error is a cluster
// that could not be asked.
type acceptingAddresses struct {
	apps  *fake.AppAddresses
	hold  *bool
	asked *func() error
}

func (a acceptingAddresses) ApplyEndpoint(ctx context.Context, _ *entity.ExecutionEnvironmentID, endpoint appaddress.Endpoint) (appaddress.Reply, error) {
	if ask := *a.asked; ask != nil {
		if err := ask(); err != nil {
			return appaddress.Reply{}, err
		}
	}
	return a.apps.ApplyEndpoint(ctx, endpoint)
}

func (a acceptingAddresses) ApplyRoute(ctx context.Context, _ *entity.ExecutionEnvironmentID, route appaddress.Route) (appaddress.Reply, error) {
	reply, err := a.apps.ApplyRoute(ctx, route)
	if err != nil || reply.Rejected || route.Key.Previous || *a.hold {
		return reply, err
	}
	return reply, a.apps.SetStatus(route.Key.Frontend, appaddress.Status{State: appaddress.StateApplied})
}

func (a acceptingAddresses) ObserveRoutes(ctx context.Context, _ *entity.ExecutionEnvironmentID, routes []appaddress.RouteKey) ([]appaddress.RouteReport, error) {
	return a.apps.ObserveRoutes(ctx, routes)
}

func (acceptingAddresses) Synced(*entity.ExecutionEnvironmentID) bool { return true }

func (a acceptingAddresses) DeleteRoute(ctx context.Context, _ *entity.ExecutionEnvironmentID, route appaddress.RouteKey) error {
	return a.apps.DeleteRoute(ctx, route)
}

// sessionAddresses is a running session with the apps `web`, `other` and `db` (TCP), and a
// gateway group with a domain and a gateway in the cluster of its resource group.
type sessionAddresses struct {
	*env
	apps           *fake.AppAddresses
	hold           bool
	asked          func() error
	store          *workersession.Store
	wake           *wakeup.Notifier
	id, main       uuid.UUID
	cluster, group uuid.UUID
	runtime        sessionmachine.Runtime
}

// newSessionAddresses makes a session of replicas kernels in its main group and runs it.
func newSessionAddresses(t *testing.T, replicas int) *sessionAddresses {
	t.Helper()
	e := &sessionAddresses{env: newEnv(t), apps: fake.NewAppAddresses(fake.NewKernels()), runtime: fake.NewTargetedKernels()}
	e.AddAgent(agentAID(), e.GroupA, 8)
	e.id, e.main = e.AddSession(e.GroupA, "apps")
	for i := 1; i < replicas; i++ {
		e.AddKernel(e.id, i+1)
	}
	e.run(func() { e.waitState(e.id, "running") })
	e.restartWriter()

	e.cluster = uuid.Must(uuid.NewV7())
	// The fixtures of the session have no row of its resource group.
	e.exec(`INSERT INTO resource_groups (id, name, scheduling_profile_id, execution_environment_id) VALUES ($1, 'apps', $2, $3)`,
		e.GroupA, uuid.Must(uuid.NewV7()), e.cluster)
	e.exec(`INSERT INTO virtual_entities (entity_type, entity_id) VALUES ('session', $1) ON CONFLICT DO NOTHING`, e.id)
	e.exec(`INSERT INTO session_apps (session_id, name, protocol, port)
		VALUES ($1, 'web', 'http', 8000), ($1, 'other', 'http', 8001), ($1, 'db', 'tcp', 5432)`, e.id)
	e.group = e.gatewayGroup("apps", "public")
	return e
}

// run runs the Machines of the session and the kernel while fn runs.
func (e *sessionAddresses) run(fn func()) {
	e.t.Helper()
	stop := e.start(e.runtime)
	defer stop()
	fn()
}

// restartWriter makes the store anew, as a restart of the worker does.
func (e *sessionAddresses) restartWriter() {
	e.t.Helper()
	var err error
	if e.wake, err = wakeup.New(e.pool, wakeup.Options{}); err != nil {
		e.t.Fatal(err)
	}
	secrets, err := secretcol.Config{}.Pool()
	if err != nil {
		e.t.Fatal(err)
	}
	if e.store, err = workersession.New(e.pool, e.wake, secrets, workersession.Options{}); err != nil {
		e.t.Fatal(err)
	}
}

// exec runs a fixture statement with the foreign keys off, as the fixtures of sessiontest do.
func (e *sessionAddresses) exec(sql string, args ...any) {
	e.t.Helper()
	e.Tx(func(tx pgx.Tx) {
		if _, err := tx.Exec(e.t.Context(), sql, args...); err != nil {
			e.t.Fatalf("%s: %v", sql, err)
		}
	})
}

// gatewayGroup adds a group of purpose with the domain <name>.example.com and its gateway.
func (e *sessionAddresses) gatewayGroup(name, purpose string) uuid.UUID {
	e.t.Helper()
	id := uuid.Must(uuid.NewV7())
	e.exec(`INSERT INTO ingress_gateway_groups (id, name, purpose, network, wildcard_domain)
		VALUES ($1, $2, $3, 'external', $4)`, id, name, purpose, name+".example.com")
	e.ingressGateway(id, name)
	return id
}

// ingressGateway adds the gateway of the group in the cluster of the session.
func (e *sessionAddresses) ingressGateway(group uuid.UUID, name string) {
	e.t.Helper()
	gateway := uuid.Must(uuid.NewV7())
	e.exec(`INSERT INTO ingress_gateways (id, ingress_gateway_group_id, execution_environment_id, kind, gateway_namespace, gateway_name)
		VALUES ($1, $2, $3, 'kubernetes', 'bai', $4)`, gateway, group, e.cluster, name)
	// The ingresses that use a gateway are put in its scope.
	e.exec(`INSERT INTO virtual_entities (entity_type, entity_id) VALUES ('ingress_gateway', $1)`, gateway)
}

// applyExtAuthz marks the ext_authz settings of the gateway of the group as applied.
func (e *sessionAddresses) applyExtAuthz(group uuid.UUID) {
	e.t.Helper()
	e.exec(`INSERT INTO ingress_gateway_auths (execution_environment_id, gateway_namespace, gateway_name, ingress_gateway_id, token_hash, state)
		SELECT execution_environment_id, gateway_namespace, gateway_name, id, sha256('x'), 'applied'
		FROM ingress_gateways WHERE ingress_gateway_group_id = $1`, group)
}

// frontend adds a pending frontend of the app, named after it, in the group.
func (e *sessionAddresses) frontend(app string, group uuid.UUID) uuid.UUID {
	e.t.Helper()
	ingress, id := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	e.exec(`INSERT INTO ingresses (id, entity_type, entity_id) VALUES ($1, 'session', $2)`, ingress, e.id)
	e.exec(`INSERT INTO virtual_entities (entity_type, entity_id) VALUES ('ingress', $1)`, ingress)
	e.exec(`INSERT INTO ingress_backends (entity_type, entity_id, app_name, ingress_id) VALUES ('session', $1, $2, $3)`, e.id, app, ingress)
	e.exec(`INSERT INTO ingress_frontends (id, ingress_id, ingress_gateway_group_id, subdomain, port, state, changed_at)
		VALUES ($1, $2, $3, $4, 443, 'pending', now())`, id, ingress, group, app)
	e.claim(id)
	return id
}

// claim adds the name and port rows the frontend refers to, for its group, name and port of now.
func (e *sessionAddresses) claim(frontend uuid.UUID) {
	e.t.Helper()
	e.exec(`INSERT INTO ingress_frontend_subdomains (ingress_gateway_group_id, subdomain, ingress_frontend_id)
		SELECT ingress_gateway_group_id, subdomain, id FROM ingress_frontends WHERE id = $1 ON CONFLICT DO NOTHING`, frontend)
	e.exec(`INSERT INTO ingress_frontend_ports (ingress_gateway_group_id, port, ingress_frontend_id)
		SELECT ingress_gateway_group_id, port, id FROM ingress_frontends WHERE id = $1 ON CONFLICT DO NOTHING`, frontend)
}

func (e *sessionAddresses) text(sql string, args ...any) (out string) {
	e.t.Helper()
	if err := e.pool.QueryRow(e.t.Context(), sql, args...).Scan(&out); err != nil {
		e.t.Fatalf("%s: %v", sql, err)
	}
	return out
}

func (e *sessionAddresses) wantFrontend(id uuid.UUID, state, url, reason string) {
	e.t.Helper()
	got := e.text(`SELECT concat_ws('|', state, coalesce(url, ''), coalesce(failure_reason, '')) FROM ingress_frontends WHERE id = $1`, id)
	if want := state + "|" + url + "|" + reason; got != want {
		e.t.Fatalf("frontend = %q, want %q", got, want)
	}
}

func (e *sessionAddresses) registered() string {
	return e.text(`SELECT coalesce(string_agg(external_kind, ',' ORDER BY external_kind, external_id), '') FROM runtime_objects
		WHERE external_kind IN ('app_route', 'session_app_service')`)
}

// due moves the last try of the frontend past the recheck time.
func (e *sessionAddresses) due(frontend uuid.UUID) {
	e.exec(`UPDATE ingress_frontends SET updated_at = now() - interval '1 hour' WHERE id = $1`, frontend)
}

func (e *sessionAddresses) sessionID() entity.SessionID {
	return entity.NewID[entity.SessionKind](e.id)
}

// write is one scan and pass of the Action of the state, on a writer made anew. It reports
// whether the session was a candidate.
func (e *sessionAddresses) write(state session.State) bool {
	e.t.Helper()
	writer, err := appwrite.New(appwrite.Options{
		Addresses: acceptingAddresses{apps: e.apps, hold: &e.hold, asked: &e.asked}, RereadAfter: time.Millisecond, RereadFor: time.Millisecond})
	if err != nil {
		e.t.Fatal(err)
	}
	actions, err := sessionmachine.AddressActions(e.store, writer)
	if err != nil {
		e.t.Fatal(err)
	}
	action := actions[slices.IndexFunc(actions, func(a reconcile.Action[session.State, session.DesiredState]) bool {
		return a.State() == state
	})]
	ctx := requestctx.WithActor(e.t.Context(), requestctx.WorkerActor())
	ids, err := action.Candidates(ctx, reconcile.Backoff{Base: time.Second, Max: time.Minute}, nil, 10)
	if err != nil {
		e.t.Fatal(err)
	}
	if len(ids) == 0 {
		return false
	}
	if _, err := action.Apply(ctx, []sessionmachine.Row{{ID: ids[0], State: state, Desired: session.DesiredRunning}}); err != nil {
		e.t.Fatal(err)
	}
	return true
}

func (e *sessionAddresses) mainKernel() string {
	return e.text(`SELECT id::text FROM kernels WHERE session_id = $1 AND is_current ORDER BY local_rank LIMIT 1`, e.id)
}

func (e *sessionAddresses) wantService(when string, ports []int32) {
	e.t.Helper()
	service, ok := e.apps.SessionService(e.sessionID())
	got := []int32{}
	for _, b := range service.Backends {
		got = append(got, *b.Port)
	}
	slices.Sort(got)
	if !ok || service.Kernel != e.mainKernel() || !slices.Equal(got, ports) {
		e.t.Fatalf("%s: Service = %q %v, %t; want the main kernel %s with the ports %v",
			when, service.Kernel, got, ok, e.mainKernel(), ports)
	}
}

func (e *sessionAddresses) routed(frontend uuid.UUID) bool {
	_, ok := e.apps.Address(entity.NewFieldID[ingressfrontend.Kind](frontend))
	return ok
}

func TestTheAddressOfARunningSessionFollowsItsMainKernel(t *testing.T) {
	t.Parallel()
	e := newSessionAddresses(t, 1)
	web, db, unknown := e.frontend("web", e.group), e.frontend("db", e.group), e.frontend("unknown", e.group)

	if !e.write(session.StateRunning) {
		t.Fatal("the session is not a candidate")
	}
	e.wantFrontend(web, "applied", "https://web.apps.example.com", "")
	e.wantFrontend(unknown, "failed", "", appaddress.ReasonNoApp)
	e.wantFrontend(db, "pending", "", "")
	if got, want := e.registered(), "app_route,session_app_service"; got != want {
		t.Fatalf("registered = %q, want %q", got, want)
	}
	e.wantService("written", []int32{5432, 8000})
	if e.write(session.StateRunning) {
		t.Fatal("a session with only a TCP frontend pending is a candidate")
	}

	// The name row of the old name goes with the rename.
	e.exec(`DELETE FROM ingress_frontend_subdomains WHERE ingress_frontend_id = $1`, web)
	e.exec(`UPDATE ingress_frontends SET subdomain = 'renamed', state = 'pending' WHERE id = $1`, web)
	e.claim(web)
	e.write(session.StateRunning)
	e.wantFrontend(web, "applied", "https://renamed.apps.example.com", "")

	first := e.mainKernel()
	e.run(func() {
		e.setDesired(e.id, "stopped", false)
		e.waitState(e.id, "stopped")
		e.setDesired(e.id, "running", false)
		e.waitState(e.id, "running")
	})
	if e.mainKernel() == first {
		t.Fatal("the session kept its kernel")
	}
	e.wantFrontend(web, "pending", "https://renamed.apps.example.com", "")
	e.write(session.StateRunning)
	e.wantService("restarted", []int32{5432, 8000})
}

func TestTheAddressOfAnAuthenticatedGroupWaitsForTheExtAuthzSettings(t *testing.T) {
	t.Parallel()
	e := newSessionAddresses(t, 1)
	group := e.gatewayGroup("auth", "authenticated")
	web := e.frontend("web", group)

	e.write(session.StateRunning)
	e.wantFrontend(web, "pending", "", appaddress.ReasonNoExtAuthz)
	if e.routed(web) || e.registered() != "" {
		t.Fatalf("written without the settings: registered %q", e.registered())
	}

	e.applyExtAuthz(group)
	e.due(web)
	e.write(session.StateRunning)
	e.wantFrontend(web, "applied", "https://web.auth.example.com", "")
}

func TestThePreviousAddressOfASessionIsClosedAfterTheNewOneApplies(t *testing.T) {
	t.Parallel()
	e := newSessionAddresses(t, 1)
	web := e.frontend("web", e.group)
	e.write(session.StateRunning)
	moved := e.gatewayGroup("moved", "authenticated")
	e.applyExtAuthz(moved)
	e.exec(`UPDATE ingress_frontends SET previous_ingress_gateway_group_id = ingress_gateway_group_id, previous_subdomain = subdomain,
		previous_port = port, ingress_gateway_group_id = $2, state = 'pending', failure_reason = NULL WHERE id = $1`, web, moved)
	e.claim(web)
	id := entity.NewFieldID[ingressfrontend.Kind](web)
	previous := func() string {
		return e.text(`SELECT coalesce(previous_subdomain, '') FROM ingress_frontends WHERE id = $1`, web)
	}

	e.hold = true
	e.write(session.StateRunning)
	if _, ok := e.apps.PreviousAddress(id); !ok || previous() == "" {
		t.Fatalf("the previous address is closed before the new one applies: route %t, row %q", ok, previous())
	}

	e.hold = false
	e.due(web)
	e.write(session.StateRunning)
	e.wantFrontend(web, "applied", "https://web.moved.example.com", "")
	if _, ok := e.apps.PreviousAddress(id); ok || previous() != "" {
		t.Fatalf("the previous address is left: route %t, row %q", ok, previous())
	}
}

func TestTheAddressOfASessionWithReplicasSendsToTheMainKernelAlone(t *testing.T) {
	t.Parallel()
	e := newSessionAddresses(t, 2)
	e.frontend("web", e.group)

	e.write(session.StateRunning)

	e.wantService("written", []int32{8000})
	if got := e.mainKernel(); got != e.main.String() {
		t.Fatalf("main kernel = %s, want %s", got, e.main)
	}
}

func TestAnAddressRegisteredBeforeARestartOfTheWorkerIsWritten(t *testing.T) {
	t.Parallel()
	e := newSessionAddresses(t, 1)
	web := e.frontend("web", e.group)
	_, ok, err := e.store.AddressTarget(e.t.Context(), e.sessionID(), entity.NewFieldID[ingressfrontend.Kind](web))
	if err != nil || !ok {
		t.Fatalf("target = %t, %v", ok, err)
	}
	e.wantFrontend(web, "pending", "", "")
	if e.routed(web) {
		t.Fatal("written before the write")
	}

	e.restartWriter()
	e.write(session.StateRunning)

	e.wantFrontend(web, "applied", "https://web.apps.example.com", "")
	if got, want := e.registered(), "app_route,session_app_service"; got != want {
		t.Fatalf("registered = %q, want %q", got, want)
	}
}

func TestTheAddressOfACreatingSessionIsWritten(t *testing.T) {
	t.Parallel()
	e := newSessionAddresses(t, 1)
	web := e.frontend("web", e.group)
	// The state of a session whose main kernel runs and another kernel does not yet.
	e.exec(`UPDATE sessions SET state = 'creating' WHERE id = $1`, e.id)

	if e.write(session.StateRunning) {
		t.Fatal("a candidate of the running Action")
	}
	if !e.write(session.StateCreating) {
		t.Fatal("not a candidate of the creating Action")
	}
	e.wantFrontend(web, "applied", "https://web.apps.example.com", "")
}

func TestTheAddressOfAnEndedSessionIsNotWrittenAndTheSessionIsKept(t *testing.T) {
	t.Parallel()
	e := newSessionAddresses(t, 1)
	web := e.frontend("web", e.group)
	e.write(session.StateRunning)

	e.run(func() {
		e.setDesired(e.id, "terminated", false)
		e.waitState(e.id, "terminated")
	})
	frontend := entity.NewFieldID[ingressfrontend.Kind](web)
	_, ok, err := e.store.AddressTarget(e.t.Context(), e.sessionID(), frontend)
	if err != nil || ok {
		t.Fatalf("target of a released frontend = %t, %v, want none", ok, err)
	}
	e.exec(`UPDATE sessions SET terminated_at = now() - interval '60 days' WHERE id = $1`, e.id)
	setPolicy(t, e.pool, policySpec{"sessions", 30, true})
	kept := func(when string) {
		t.Helper()
		if err := retentionJob(t, e.pool).Once(t.Context()); err != nil {
			t.Fatal(err)
		}
		if got := e.text(`SELECT count(*)::text FROM sessions WHERE id = $1`, e.id); got != "1" {
			t.Fatalf("%s: the session is deleted", when)
		}
	}
	kept("releasing frontend")
	// The end asked for the purge of the ingress, which stays until its last address is closed.
	purges := func() string {
		return e.text(`SELECT concat_ws('|', count(*) FILTER (WHERE category = 'desired_state' AND to_state = 'purged'),
			count(*) FILTER (WHERE category = 'state' AND from_state = 'purging' AND to_state = 'purged'))
			FROM transition_history WHERE target_type = 'ingress'`)
	}
	if got := purges(); got != "1|0" {
		t.Fatalf("purges requested and completed after the end = %s, want 1|0", got)
	}

	released, err := workerreleased.New(e.pool, e.wake)
	if err != nil {
		t.Fatal(err)
	}
	woken := e.wakes()
	woken()
	if err := released.Remove(requestctx.WithActor(t.Context(), requestctx.WorkerActor()), frontend); err != nil {
		t.Fatal(err)
	}
	if woken() {
		t.Fatal("woken with no frontend to write")
	}
	if got, want := e.registered(), "session_app_service"; got != want {
		t.Fatalf("registered after the removal = %q, want %q", got, want)
	}
	if got := purges(); got != "1|1" {
		t.Fatalf("purges requested and completed after the removal = %s, want 1|1", got)
	}
	kept("registered Service")
}

// wakes listens for the wake-ups of e.wake and returns a function that reads whether one of the
// sessions was sent since it was last called. It waits for a mark made after the call, so that a
// wake-up marked before it has been sent.
func (e *sessionAddresses) wakes() func() bool {
	t := e.t
	t.Helper()
	conn, err := e.pool.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(t.Context(), `LISTEN `+pgx.Identifier{wakeup.Channel}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	sent := make(chan struct{})
	go func() {
		defer close(sent)
		// The context of the test ends before its cleanups run.
		_ = e.wake.Run(t.Context())
	}()
	t.Cleanup(func() {
		defer conn.Release()
		<-sent
	})
	return func() (woken bool) {
		t.Helper()
		wait, stop := context.WithTimeout(t.Context(), waitFor)
		defer stop()
		// The second mark is sent in a later flush than every mark made before the call.
		for _, barrier := range []entity.Type{"barrier-one", "barrier-two"} {
			e.wake.Notify(barrier)
			for got := entity.Type(""); got != barrier; {
				n, err := conn.Conn().WaitForNotification(wait)
				if err != nil {
					t.Fatalf("wait for the %s: %v", barrier, err)
				}
				got = entity.Type(n.Payload)
				woken = woken || got == session.Type()
			}
		}
		return woken
	}
}

// record records a pass of the state that wrote nothing.
func (e *sessionAddresses) record(state session.State) {
	e.t.Helper()
	ctx := requestctx.WithActor(e.t.Context(), requestctx.WorkerActor())
	if err := e.store.RecordAddresses(ctx, state, e.sessionID(), nil); err != nil {
		e.t.Fatal(err)
	}
}

// A session with two kernels in its main group, of which only the one of rank 1 runs, has no
// main kernel to send to yet.
func TestASessionWhoseMainKernelDoesNotRunIsNotACandidate(t *testing.T) {
	t.Parallel()
	e := newSessionAddresses(t, 2)
	web := e.frontend("web", e.group)
	e.exec(`UPDATE sessions SET state = 'creating' WHERE id = $1`, e.id)
	e.exec(`UPDATE kernels SET state = 'creating' WHERE id = $1`, e.main)
	woken := e.wakes()

	if e.write(session.StateCreating) {
		t.Error("a candidate with the main kernel not running")
	}
	e.record(session.StateCreating)
	if woken() {
		t.Error("woken for a frontend that cannot be written yet")
	}
	e.wantFrontend(web, "pending", "", "")

	e.exec(`UPDATE kernels SET state = 'running' WHERE id = $1`, e.main)
	e.record(session.StateCreating)
	if !woken() {
		t.Error("not woken once the main kernel runs")
	}
}

// A pass ends the failures of its own write in the state it wrote alone.
func TestAPassRecordsACompletionOnlyAfterAFailureOfItsOwnState(t *testing.T) {
	t.Parallel()
	writeFailed := func(state session.State) history.Changes {
		return history.Changes{Failures: []history.Failure{{State: lifecycle.State(state),
			Phase: session.PhaseWriteAddress, ErrorCode: session.CodeAddressUnreached}}}
	}
	moved := func(from, to session.State, result history.Result) history.Changes {
		return history.Changes{States: []history.StateChange{{From: lifecycle.State(from), To: lifecycle.State(to), Result: result}}}
	}
	for name, c := range map[string]struct {
		rows []history.Changes
		want string
	}{
		"another transition failed during the write": {
			rows: []history.Changes{moved(session.StateRunning, session.StateTerminating, history.ResultFailure)}, want: "0"},
		"the write failed while creating": {
			rows: []history.Changes{writeFailed(session.StateCreating),
				moved(session.StateCreating, session.StateRunning, history.ResultSuccess)}, want: "0"},
		"the write failed while running": {rows: []history.Changes{writeFailed(session.StateRunning)}, want: "1"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newSessionAddresses(t, 1)
			ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())
			for _, changes := range c.rows {
				for i := range changes.Failures {
					changes.Failures[i].Target = e.sessionID().Runtime()
				}
				for i := range changes.States {
					changes.States[i].Target = e.sessionID().Runtime()
				}
				err := pgx.BeginFunc(ctx, e.pool, func(tx pgx.Tx) error { return history.New().Record(ctx, tx, changes) })
				if err != nil {
					t.Fatal(err)
				}
			}

			e.record(session.StateRunning)

			got := e.text(`SELECT count(*)::text FROM transition_history
				WHERE target_id = $1 AND phase = $2 AND result = 'success'`, e.id, session.PhaseWriteAddress)
			if got != c.want {
				t.Fatalf("completions of the write = %s, want %s", got, c.want)
			}
		})
	}
}

func TestAnAddressTheClusterCouldNotBeAskedForIsWrittenAgain(t *testing.T) {
	t.Parallel()
	e := newSessionAddresses(t, 1)
	web := e.frontend("web", e.group)
	e.asked = func() error { return errors.New("no route to the cluster") }
	completions := func() string {
		return e.text(`SELECT count(*)::text FROM transition_history
			WHERE target_id = $1 AND phase = $2 AND result = 'success'`, e.id, session.PhaseWriteAddress)
	}

	e.write(session.StateRunning)
	e.wantFrontend(web, "pending", "", appaddress.ReasonUnreached)
	e.exec(`UPDATE transition_history SET updated_at = now() + interval '1 hour' WHERE target_id = $1 AND phase = $2`,
		e.id, session.PhaseWriteAddress)
	if e.write(session.StateRunning) {
		t.Fatal("a candidate within the backoff of the failure")
	}

	e.asked = nil
	e.exec(`UPDATE transition_history SET updated_at = now() - interval '1 hour' WHERE target_id = $1 AND phase = $2`,
		e.id, session.PhaseWriteAddress)
	if !e.write(session.StateRunning) {
		t.Fatal("not a candidate after the backoff")
	}
	e.wantFrontend(web, "applied", "https://web.apps.example.com", "")
	if got := completions(); got != "1" {
		t.Fatalf("completions of the write = %s, want 1", got)
	}
}

func TestAWriteDoesNotOverwriteAFrontendReleasedDuringIt(t *testing.T) {
	t.Parallel()
	for name, answer := range map[string]error{"answered": nil, "not answered": errors.New("no route to the cluster")} {
		t.Run(name, func(t *testing.T) {
			e := newSessionAddresses(t, 1)
			web := e.frontend("web", e.group)
			e.asked = func() error {
				e.exec(`UPDATE ingress_frontends SET state = 'releasing', changed_at = now() WHERE id = $1`, web)
				return answer
			}

			if !e.write(session.StateRunning) {
				t.Fatal("the session is not a candidate")
			}

			e.wantFrontend(web, "releasing", "", "")
			// The registration stays, so that the worker closes what was written.
			if got, want := e.registered(), "app_route,session_app_service"; got != want {
				t.Fatalf("registered = %q, want %q", got, want)
			}
			if e.write(session.StateRunning) {
				t.Fatal("a releasing frontend is written again")
			}
		})
	}
}

// The removal of a released frontend whose ingress is being purged takes a backend from the
// session, so its other frontends are written again. One whose ingress stays changes nothing.
func TestTheRemovalOfAReleasedFrontendWritesTheOtherAddressesOfALostBackend(t *testing.T) {
	t.Parallel()
	for name, purged := range map[string]bool{"purged ingress": true, "kept ingress": false} {
		t.Run(name, func(t *testing.T) {
			e := newSessionAddresses(t, 1)
			web, other := e.frontend("web", e.group), e.frontend("other", e.group)
			e.write(session.StateRunning)
			e.wantService("written", []int32{8000, 8001})
			if purged {
				e.exec(`UPDATE ingresses SET desired_state = 'purged'
					WHERE id = (SELECT ingress_id FROM ingress_frontends WHERE id = $1)`, web)
			}
			e.exec(`UPDATE ingress_frontends SET state = 'releasing' WHERE id = $1`, web)
			released, err := workerreleased.New(e.pool, e.wake)
			if err != nil {
				t.Fatal(err)
			}
			woken := e.wakes()
			woken()
			remove := func() {
				t.Helper()
				ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())
				if err := released.Remove(ctx, entity.NewFieldID[ingressfrontend.Kind](web)); err != nil {
					t.Fatal(err)
				}
			}

			remove()

			if got := woken(); got != purged {
				t.Fatalf("woken = %t, want %t", got, purged)
			}
			state := "applied"
			if purged {
				state = "pending"
			}
			e.wantFrontend(other, state, "https://other.apps.example.com", "")
			remove()
			if woken() {
				t.Fatal("woken by a removal of a frontend that is gone")
			}
			if purged {
				e.write(session.StateRunning)
				e.wantFrontend(other, "applied", "https://other.apps.example.com", "")
				e.wantService("after the removal", []int32{8001})
			}
		})
	}
}

func TestASessionAddressWithNoIngressGatewayOrDomainFailsUntilItIsPending(t *testing.T) {
	t.Parallel()
	e := newSessionAddresses(t, 1)
	group := uuid.Must(uuid.NewV7())
	e.exec(`INSERT INTO ingress_gateway_groups (id, name, purpose, network, wildcard_domain)
		VALUES ($1, 'bare', 'public', 'external', 'bare.example.com')`, group)
	web := e.frontend("web", group)
	const noGateway = "the cluster has no ingress gateway of the ingress gateway group"
	pend := func() {
		e.exec(`UPDATE ingress_frontends SET state = 'pending', failure_reason = NULL WHERE id = $1`, web)
	}

	e.write(session.StateRunning)
	e.wantFrontend(web, "failed", "", noGateway)
	if e.routed(web) || e.registered() != "" {
		t.Fatalf("written with no gateway: registered %q", e.registered())
	}

	e.ingressGateway(group, "bare")
	if e.write(session.StateRunning) {
		t.Fatal("a failed frontend is written again")
	}
	pend()
	e.write(session.StateRunning)
	e.wantFrontend(web, "applied", "https://web.bare.example.com", "")

	e.exec(`UPDATE ingress_gateway_groups SET wildcard_domain = NULL WHERE id = $1`, group)
	pend()
	e.write(session.StateRunning)
	e.wantFrontend(web, "failed", "https://web.bare.example.com", "the ingress gateway group has no domain")
}
