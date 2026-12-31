package app_test

import (
	"context"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/reconcile"
	"github.com/lablup/backend.ai/internal/runtime/fake"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
	workerreleased "github.com/lablup/backend.ai/internal/store/worker/releasedfrontend"
	workersession "github.com/lablup/backend.ai/internal/store/worker/session"
	"github.com/lablup/backend.ai/internal/worker/appwrite"
	sessionmachine "github.com/lablup/backend.ai/internal/worker/machines/session"
)

// acceptingAddresses is the fake runtime of app addresses whose cluster accepts every route.
type acceptingAddresses struct{ apps *fake.AppAddresses }

func (a acceptingAddresses) ApplyAppAddress(ctx context.Context, _ *entity.ExecutionEnvironmentID, address appaddress.Address) (appaddress.Reply, error) {
	reply, err := a.apps.ApplyAppAddress(ctx, address)
	if err != nil || reply.Rejected || address.Previous {
		return reply, err
	}
	return reply, a.apps.SetStatus(address.Frontend, appaddress.Status{State: appaddress.StateApplied})
}

func (a acceptingAddresses) ObserveAppAddress(ctx context.Context, _ *entity.ExecutionEnvironmentID, id ingressfrontend.FrontendID) (appaddress.Status, error) {
	return a.apps.ObserveAppAddress(ctx, id)
}

func (a acceptingAddresses) DeleteAppPreviousRoute(ctx context.Context, _ *entity.ExecutionEnvironmentID, id ingressfrontend.FrontendID) error {
	return a.apps.DeleteAppPreviousRoute(ctx, id)
}

// sessionAddresses is a running session of the apps `web`, `other` and `db` (TCP) with a frontend
// of `web`, of `db` and of an app it does not have, in a group with a domain and a gateway.
type sessionAddresses struct {
	*env
	apps             *fake.AppAddresses
	store            *workersession.Store
	action           reconcile.Action[session.State, session.DesiredState]
	id               uuid.UUID
	web, db, unknown uuid.UUID
	wake             *wakeup.Notifier
	stopWorker       func()
	runtime          sessionmachine.Runtime
}

func newSessionAddresses(t *testing.T) *sessionAddresses {
	t.Helper()
	e := &sessionAddresses{env: newEnv(t), apps: fake.NewAppAddresses(fake.NewKernels()), runtime: fake.NewTargetedKernels()}
	e.AddAgent(agentAID(), e.GroupA, 8)
	e.id, _ = e.AddSession(e.GroupA, "apps")
	e.stopWorker = e.start(e.runtime)
	e.waitState(e.id, "running")
	e.stopWorker()

	wake, err := wakeup.New(e.pool, wakeup.Options{})
	e.wake = wake
	if err != nil {
		t.Fatal(err)
	}
	secrets, err := secretcol.Config{}.Pool()
	if err != nil {
		t.Fatal(err)
	}
	if e.store, err = workersession.New(e.pool, wake, secrets, workersession.Options{}); err != nil {
		t.Fatal(err)
	}
	writer, err := appwrite.New(appwrite.Options{Addresses: acceptingAddresses{e.apps}})
	if err != nil {
		t.Fatal(err)
	}
	actions, err := sessionmachine.AddressActions(e.store, writer)
	if err != nil {
		t.Fatal(err)
	}
	e.action = actions[slices.IndexFunc(actions, func(a reconcile.Action[session.State, session.DesiredState]) bool {
		return a.State() == session.StateRunning
	})]

	cluster := uuid.Must(uuid.NewV7())
	e.exec(`UPDATE resource_groups SET execution_environment_id = $2 WHERE id = $1`, e.GroupA, cluster)
	group := e.row(`INSERT INTO ingress_gateway_groups (name, purpose, network, wildcard_domain)
		VALUES ('apps', 'public', 'external', 'apps.example.com') RETURNING id`)
	e.exec(`INSERT INTO ingress_gateways (ingress_gateway_group_id, execution_environment_id, kind, gateway_namespace, gateway_name)
		VALUES ($1, $2, 'kubernetes', 'bai', 'apps')`, group, cluster)
	e.exec(`INSERT INTO session_apps (session_id, name, protocol, port)
		VALUES ($1, 'web', 'http', 8000), ($1, 'other', 'http', 8001), ($1, 'db', 'tcp', 5432)`, e.id)
	frontend := func(app string) uuid.UUID {
		ingress := e.row(`INSERT INTO ingresses (entity_type, entity_id) VALUES ('session', $1) RETURNING id`, e.id)
		e.exec(`INSERT INTO virtual_entities (entity_type, entity_id) VALUES ('ingress', $1)`, ingress)
		e.exec(`INSERT INTO ingress_backends (entity_type, entity_id, app_name, ingress_id) VALUES ('session', $1, $2, $3)`, e.id, app, ingress)
		return e.row(`INSERT INTO ingress_frontends (ingress_id, ingress_gateway_group_id, subdomain, port, state, changed_at)
			VALUES ($1, $2, $3, 443, 'pending', now()) RETURNING id`, ingress, group, app)
	}
	e.web, e.db, e.unknown = frontend("web"), frontend("db"), frontend("unknown")
	return e
}

func (e *sessionAddresses) exec(sql string, args ...any) {
	e.t.Helper()
	execSQL(e.t, e.pool, sql, args...)
}

func (e *sessionAddresses) row(sql string, args ...any) (id uuid.UUID) {
	e.t.Helper()
	if err := e.pool.QueryRow(e.t.Context(), sql, args...).Scan(&id); err != nil {
		e.t.Fatalf("%s: %v", sql, err)
	}
	return id
}

func (e *sessionAddresses) text(sql string, args ...any) (out string) {
	e.t.Helper()
	if err := e.pool.QueryRow(e.t.Context(), sql, args...).Scan(&out); err != nil {
		e.t.Fatalf("%s: %v", sql, err)
	}
	return out
}

func (e *sessionAddresses) frontend(id uuid.UUID) string {
	return e.text(`SELECT concat_ws('|', state, coalesce(url, ''), coalesce(failure_reason, '')) FROM ingress_frontends WHERE id = $1`, id)
}

func (e *sessionAddresses) registered() string {
	return e.text(`SELECT coalesce(string_agg(external_kind, ',' ORDER BY external_kind, external_id), '') FROM runtime_objects
		WHERE external_kind IN ('app_route', 'session_app_service')`)
}

// write is one pass of the Action on the session.
func (e *sessionAddresses) write() {
	e.t.Helper()
	ctx := requestctx.WithActor(e.t.Context(), requestctx.WorkerActor())
	rows := []sessionmachine.Row{{ID: entity.NewID[entity.SessionKind](e.id).Runtime(), State: session.StateRunning, Desired: session.DesiredRunning}}
	if _, err := e.action.Apply(ctx, rows); err != nil {
		e.t.Fatal(err)
	}
}

func (e *sessionAddresses) mainKernel() string {
	return e.text(`SELECT id::text FROM kernels WHERE session_id = $1 AND is_current`, e.id)
}

func (e *sessionAddresses) wantService(when string) {
	e.t.Helper()
	service, ok := e.apps.SessionService(entity.NewID[entity.SessionKind](e.id))
	ports := []int32{}
	for _, b := range service.Backends {
		ports = append(ports, *b.Port)
	}
	slices.Sort(ports)
	if !ok || service.Kernel != e.mainKernel() || !slices.Equal(ports, []int32{5432, 8000}) {
		e.t.Fatalf("%s: Service = %q %v, %t; want the main kernel %s with the ports of web and db",
			when, service.Kernel, ports, ok, e.mainKernel())
	}
}

func TestTheAddressOfARunningSessionFollowsItsMainKernel(t *testing.T) {
	e := newSessionAddresses(t)

	e.write()
	if got, want := e.frontend(e.web), "applied|https://web.apps.example.com|"; got != want {
		t.Fatalf("frontend = %q, want %q", got, want)
	}
	if got, want := e.frontend(e.unknown), "failed||"+appaddress.ReasonNoApp; got != want {
		t.Fatalf("frontend of an app the session has not = %q, want %q", got, want)
	}
	if got, want := e.frontend(e.db), "pending||"; got != want {
		t.Fatalf("frontend of a TCP app = %q, want %q", got, want)
	}
	if got, want := e.registered(), "app_route,session_app_service"; got != want {
		t.Fatalf("registered = %q, want %q", got, want)
	}
	e.wantService("written")

	first := e.mainKernel()
	e.stopWorker = e.start(e.runtime)
	e.setDesired(e.id, "stopped", false)
	e.waitState(e.id, "stopped")
	e.setDesired(e.id, "running", false)
	e.waitState(e.id, "running")
	e.stopWorker()
	if e.mainKernel() == first {
		t.Fatal("the session kept its kernel")
	}
	if got, want := e.frontend(e.web), "pending|https://web.apps.example.com|"; got != want {
		t.Fatalf("frontend after the restart = %q, want %q", got, want)
	}
	e.write()
	e.wantService("restarted")
}

func TestTheAddressOfAnEndedSessionIsNotWrittenAndTheSessionIsKept(t *testing.T) {
	e := newSessionAddresses(t)
	e.write()

	e.stopWorker = e.start(e.runtime)
	e.setDesired(e.id, "terminated", false)
	e.waitState(e.id, "terminated")
	e.stopWorker()
	id := entity.NewID[entity.SessionKind](e.id)
	_, ok, err := e.store.AddressTarget(e.t.Context(), id, entity.NewFieldID[ingressfrontend.Kind](e.web))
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

	released, err := workerreleased.New(e.pool, e.wake)
	if err != nil {
		t.Fatal(err)
	}
	if err := released.Remove(requestctx.WithActor(t.Context(), requestctx.WorkerActor()), entity.NewFieldID[ingressfrontend.Kind](e.web)); err != nil {
		t.Fatal(err)
	}
	if got, want := e.registered(), "session_app_service"; got != want {
		t.Fatalf("registered after the removal = %q, want %q", got, want)
	}
	kept("registered Service")
}
