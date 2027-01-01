package app_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressgateway"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/domain/gatewayauth"
	"github.com/lablup/backend.ai/internal/reconcile"
	"github.com/lablup/backend.ai/internal/runtime/fake"
	workergatewayauth "github.com/lablup/backend.ai/internal/store/worker/gatewayauth"
	leasestore "github.com/lablup/backend.ai/internal/store/worker/lease"
	"github.com/lablup/backend.ai/internal/worker/environment"
	gatewayauthjob "github.com/lablup/backend.ai/internal/worker/periodic/gatewayauth"
)

const gatewayAuthHolder = "worker-1"

// gatewayAuthCluster is the environment of the test: the fake one, with the requests counted and failed.
type gatewayAuthCluster struct {
	*environment.FakeEnvironment
	// applied are the settings of each write, in order.
	applied []gatewayauth.Auth
	// failApply and failObserve are returned by every such request while they are set. The error
	// of a write shows its token and an address, as the one of a real cluster may.
	failApply, failObserve bool
	// hang makes an observation wait until its time runs out.
	hang                bool
	observed, deletions int
}

func (c *gatewayAuthCluster) GatewayAuths() environment.GatewayAuthRuntime { return c }

func (c *gatewayAuthCluster) ApplyGatewayAuth(ctx context.Context, auth gatewayauth.Auth) (gatewayauth.Reply, error) {
	c.applied = append(c.applied, auth)
	if c.failApply {
		return gatewayauth.Reply{}, errors.New("no answer from " + clusterAddress + " for the value " + string(auth.Token))
	}
	return c.GatewayAuth.ApplyGatewayAuth(ctx, auth)
}

func (c *gatewayAuthCluster) ObserveGatewayAuth(ctx context.Context, want gatewayauth.Auth) (gatewayauth.Status, error) {
	c.observed++
	if c.hang {
		<-ctx.Done()
		return gatewayauth.Status{}, ctx.Err()
	}
	if c.failObserve {
		return gatewayauth.Status{}, errors.New("no answer")
	}
	return c.GatewayAuth.ObserveGatewayAuth(ctx, want)
}

func (c *gatewayAuthCluster) DeleteGatewayAuth(ctx context.Context, deletion gatewayauth.Deletion) (gatewayauth.Removal, error) {
	c.deletions++
	return c.GatewayAuth.DeleteGatewayAuth(ctx, deletion)
}

// accept makes the cluster say that the Gateway enforces its settings.
func (c *gatewayAuthCluster) accept(t *testing.T, gateway string) {
	t.Helper()
	if err := c.GatewayAuth.SetStatus(gateway, gatewayauth.Status{Applied: true}); err != nil {
		t.Fatal(err)
	}
}

func (c *gatewayAuthCluster) token(t *testing.T, gateway string) gatewayauth.Token {
	t.Helper()
	auth, ok := c.GatewayAuth.Settings(gateway)
	if !ok {
		t.Fatalf("no settings of the Gateway %s", gateway)
	}
	return auth.Token
}

func (c *gatewayAuthCluster) written(gateway string) bool {
	_, ok := c.GatewayAuth.Settings(gateway)
	return ok
}

// gatewayAuthRuntimes holds the environments of the test.
type gatewayAuthRuntimes struct {
	clusters map[entity.ExecutionEnvironmentID]*gatewayAuthCluster
	// notLoaded and namespace are what the registry and the registration say.
	notLoaded, unavailable bool
	namespace              *string
}

func (r *gatewayAuthRuntimes) Loaded() bool { return !r.notLoaded }

func (r *gatewayAuthRuntimes) Lookup(id entity.ExecutionEnvironmentID) (environment.Registered, bool) {
	c, ok := r.clusters[id]
	if !ok || r.unavailable {
		return environment.Registered{}, false
	}
	return environment.Registered{Registration: executionenvironment.Registration{Namespace: r.namespace}, Env: c}, true
}

type gatewayAuthEnv struct {
	t        *testing.T
	pool     *pgxpool.Pool
	store    *workergatewayauth.Store
	cluster  *gatewayAuthCluster
	id       uuid.UUID
	logs     *strings.Builder
	runtimes *gatewayAuthRuntimes
	timeout  time.Duration
	job      *gatewayauthjob.Job
}

// newGatewayAuthEnv builds the job on a test database with one cluster; the test is skipped under -short.
func newGatewayAuthEnv(t *testing.T) *gatewayAuthEnv {
	t.Helper()
	pool := migrationtest.New(t)
	store, err := workergatewayauth.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	e := &gatewayAuthEnv{t: t, pool: pool, store: store, logs: &strings.Builder{}}
	e.cluster = &gatewayAuthCluster{FakeEnvironment: environment.NewFakeEnvironment("e1")}
	e.id = e.insert(`INSERT INTO execution_environments (name, kind) VALUES ('e1', 'fake') RETURNING id`)
	e.runtimes = &gatewayAuthRuntimes{clusters: map[entity.ExecutionEnvironmentID]*gatewayAuthCluster{entity.NewID[entity.ExecutionEnvironmentKind](e.id): e.cluster}}
	e.exec(`INSERT INTO leases (name, holder, term, expires_at) VALUES ($1, $2, 1, now() + interval '1 hour')`, gatewayauthjob.Name, gatewayAuthHolder)
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(e.logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(previous) })
	e.restart()
	return e
}

// restart replaces the job with one that has no token in memory.
func (e *gatewayAuthEnv) restart() {
	e.t.Helper()
	e.build(gatewayauthjob.API{Service: "manager-api", Port: 8081})
}

func (e *gatewayAuthEnv) build(api gatewayauthjob.API) {
	e.t.Helper()
	leases, err := leasestore.New(e.pool)
	if err != nil {
		e.t.Fatal(err)
	}
	job, err := gatewayauthjob.New(gatewayauthjob.Deps{
		Store: e.store, Runtimes: e.runtimes, Leases: leases, Clock: reconcile.SystemClock{}, API: api, Holder: gatewayAuthHolder,
	}, gatewayauthjob.Options{Grace: time.Nanosecond, CallTimeout: e.timeout})
	if err != nil {
		e.t.Fatal(err)
	}
	e.job = job
}

func (e *gatewayAuthEnv) pass() {
	e.t.Helper()
	if err := e.job.Once(e.t.Context()); err != nil {
		e.t.Fatal(err)
	}
}

func (e *gatewayAuthEnv) insert(query string, args ...any) (id uuid.UUID) {
	e.t.Helper()
	if err := e.pool.QueryRow(e.t.Context(), query, args...).Scan(&id); err != nil {
		e.t.Fatal(err)
	}
	return id
}

func (e *gatewayAuthEnv) exec(query string, args ...any) {
	e.t.Helper()
	if _, err := e.pool.Exec(e.t.Context(), query, args...); err != nil {
		e.t.Fatal(err)
	}
}

func (e *gatewayAuthEnv) ingressGateway(purpose, gateway string) ingressgateway.IngressGatewayID {
	e.t.Helper()
	return entity.NewID[ingressgateway.Kind](e.insert(`INSERT INTO ingress_gateways (ingress_gateway_group_id, execution_environment_id, kind, gateway_namespace, gateway_name)
		VALUES ((SELECT id FROM ingress_gateway_groups WHERE purpose = $1 AND is_default), $2, 'kubernetes', 'ns', $3) RETURNING id`, purpose, e.id, gateway))
}

// authenticatedOf adds an authenticated ingress gateway of a new group on the Gateway.
func (e *gatewayAuthEnv) authenticatedOf(group, gateway string) ingressgateway.IngressGatewayID {
	e.t.Helper()
	id := e.insert(`INSERT INTO ingress_gateway_groups (name, purpose, network) VALUES ($1, 'authenticated', 'internal') RETURNING id`, group)
	return entity.NewID[ingressgateway.Kind](e.insert(`INSERT INTO ingress_gateways (ingress_gateway_group_id, execution_environment_id, kind, gateway_namespace, gateway_name)
		VALUES ($1, $2, 'kubernetes', 'ns', $3) RETURNING id`, id, e.id, gateway))
}

// publicFrontend adds a frontend of the default public group and the route of its address on the
// Gateway.
func (e *gatewayAuthEnv) publicFrontend(gateway string) uuid.UUID {
	e.t.Helper()
	target := uuid.Must(uuid.NewV7())
	e.exec(`INSERT INTO virtual_entities (entity_type, entity_id) VALUES ('session', $1)`, target)
	backend := e.insert(`WITH i AS (INSERT INTO ingresses (entity_type, entity_id) VALUES ('session', $1) RETURNING id, entity_type, entity_id)
		INSERT INTO ingress_backends (entity_type, entity_id, app_name, ingress_id) SELECT entity_type, entity_id, 'app', id FROM i RETURNING id`, target)
	frontend := uuid.Must(uuid.NewV7())
	e.exec(`WITH g AS (SELECT id FROM ingress_gateway_groups WHERE purpose = 'public' AND is_default),
		f AS (INSERT INTO ingress_frontends (id, ingress_id, ingress_gateway_group_id, subdomain, port)
			SELECT $1, (SELECT ingress_id FROM ingress_backends WHERE id = $2), id, 'app', 443 FROM g),
		s AS (INSERT INTO ingress_frontend_subdomains (ingress_gateway_group_id, subdomain, ingress_frontend_id) SELECT id, 'app', $1 FROM g)
		INSERT INTO ingress_frontend_ports (ingress_gateway_group_id, port, ingress_frontend_id) SELECT id, 443, $1 FROM g`, frontend, backend)
	e.exec(`UPDATE ingress_gateway_groups SET wildcard_domain = 'example.com' WHERE purpose = 'public' AND is_default`)
	e.route(frontend, gateway, "app.example.com")
	return frontend
}

// route writes the route of the frontend on the Gateway with the host name.
func (e *gatewayAuthEnv) route(frontend uuid.UUID, gateway, host string) {
	e.t.Helper()
	backend := entity.NewFieldID[ingressfrontend.BackendKind](frontend)
	reply, err := e.cluster.AppAddress.ApplyAppAddress(e.t.Context(), appaddress.Address{
		Frontend: entity.NewFieldID[ingressfrontend.Kind](frontend), Gateway: appaddress.Gateway{Name: gateway},
		Hostname: host, Backend: backend, Backends: []appaddress.Backend{{ID: backend}},
		Groups: []appaddress.Group{{ID: uuid.Must(uuid.NewV7()), Weight: 100}},
	})
	if err != nil || reply.Rejected {
		e.t.Fatalf("apply the address: %+v, %v", reply, err)
	}
}

// previousAddress gives the frontend a previous address, of the default group of purpose.
func (e *gatewayAuthEnv) previousAddress(frontend uuid.UUID, purpose string) {
	e.t.Helper()
	e.exec(`WITH g AS (SELECT id FROM ingress_gateway_groups WHERE purpose = $2 AND is_default),
		s AS (INSERT INTO ingress_frontend_subdomains (ingress_gateway_group_id, subdomain, ingress_frontend_id) SELECT id, 'old', $1 FROM g),
		p AS (INSERT INTO ingress_frontend_ports (ingress_gateway_group_id, port, ingress_frontend_id) SELECT id, 8443, $1 FROM g)
		UPDATE ingress_frontends f SET previous_ingress_gateway_group_id = g.id, previous_subdomain = 'old', previous_port = 8443,
			url = 'https://old.example.com:8443'
		FROM g WHERE f.id = $1`, frontend, purpose)
}

// record is the saved state and reason of the Gateway, empty with no record.
func (e *gatewayAuthEnv) record(gateway string) (state, reason string) {
	e.t.Helper()
	err := e.pool.QueryRow(e.t.Context(), `SELECT COALESCE(max(state), ''), COALESCE(max(failure_reason), '')
		FROM ingress_gateway_auths WHERE gateway_name = $1`, gateway).Scan(&state, &reason)
	if err != nil {
		e.t.Fatal(err)
	}
	return state, reason
}

func (e *gatewayAuthEnv) wantState(gateway string, state gatewayauth.State) {
	e.t.Helper()
	if got, reason := e.record(gateway); got != string(state) {
		e.t.Fatalf("state of %s = %q (%s), want %q", gateway, got, reason, state)
	}
}

// hashes are the hashes of the component tokens the api takes, the newest last.
func (e *gatewayAuthEnv) hashes() (out [][]byte) {
	e.t.Helper()
	err := e.pool.QueryRow(e.t.Context(), `SELECT COALESCE(array_agg(token_hash ORDER BY created_at), '{}') FROM ingress_component_tokens`).Scan(&out)
	if err != nil {
		e.t.Fatal(err)
	}
	return out
}

func (e *gatewayAuthEnv) wantHashes(tokens ...gatewayauth.Token) {
	e.t.Helper()
	got := e.hashes()
	want := make([][]byte, len(tokens))
	for i, token := range tokens {
		want[i] = token.Hash()
	}
	if !slices.EqualFunc(got, want, bytes.Equal) {
		e.t.Fatalf("%d hashes, want those of the %d tokens", len(got), len(want))
	}
}

// applied registers an authenticated ingress gateway on the Gateway apps and has its settings applied.
func (e *gatewayAuthEnv) applied() ingressgateway.IngressGatewayID {
	e.t.Helper()
	id := e.ingressGateway("authenticated", "apps")
	e.pass()
	e.cluster.accept(e.t, "apps")
	e.pass()
	e.wantState("apps", gatewayauth.StateApplied)
	return id
}

func (e *gatewayAuthEnv) age() {
	e.t.Helper()
	e.exec(`UPDATE ingress_component_tokens SET created_at = now() - interval '8 days'`)
}

//nolint:paralleltest // newGatewayAuthEnv replaces the default logger
func TestTheSettingsAreAppliedAndTheTokenRotated(t *testing.T) {
	e := newGatewayAuthEnv(t)
	e.ingressGateway("authenticated", "apps")
	e.pass()
	e.wantState("apps", gatewayauth.StatePending)
	first := e.cluster.token(t, "apps")
	e.wantHashes(first)
	e.cluster.accept(t, "apps")
	e.pass()
	e.pass()
	e.wantState("apps", gatewayauth.StateApplied)
	if len(e.cluster.applied) != 1 {
		t.Errorf("%d writes, want one", len(e.cluster.applied))
	}

	e.age()
	e.pass()
	next := e.cluster.token(t, "apps")
	e.wantState("apps", gatewayauth.StatePending)
	e.age()
	e.pass()
	e.wantHashes(first, next)
	e.cluster.accept(t, "apps")
	e.exec(`UPDATE ingress_component_tokens SET created_at = now()`)
	e.pass()
	e.wantState("apps", gatewayauth.StateApplied)
	e.wantHashes(next)
	if len(e.cluster.applied) != 2 {
		t.Errorf("%d writes, want two", len(e.cluster.applied))
	}
}

//nolint:paralleltest // newGatewayAuthEnv replaces the default logger
func TestAPublicIngressGatewayGetsNoSettings(t *testing.T) {
	e := newGatewayAuthEnv(t)
	e.ingressGateway("public", "apps")
	e.pass()
	if e.cluster.written("apps") || len(e.cluster.applied) != 0 || len(e.hashes()) != 0 {
		t.Fatal("settings of a public ingress gateway")
	}
}

// Settings that are written and not accepted are neither written again nor given a new token.
//
//nolint:paralleltest // newGatewayAuthEnv replaces the default logger
func TestSettingsNotAcceptedAreLeftAlone(t *testing.T) {
	e := newGatewayAuthEnv(t)
	e.applied()
	token := e.cluster.token(t, "apps")
	if err := e.cluster.GatewayAuth.SetStatus("apps", gatewayauth.Status{Reason: "Accepted=False"}); err != nil {
		t.Fatal(err)
	}
	e.age()
	for range 3 {
		e.pass()
		e.restart()
	}
	if state, reason := e.record("apps"); state != "pending" || reason != "Accepted=False" {
		t.Errorf("record = %s %q", state, reason)
	}
	if len(e.cluster.applied) != 1 {
		t.Errorf("%d writes, want one", len(e.cluster.applied))
	}
	e.wantHashes(token)
}

// A failed observation keeps the state that was saved, and issues and writes nothing.
//
//nolint:paralleltest // newGatewayAuthEnv replaces the default logger
func TestAFailedObservationChangesNothing(t *testing.T) {
	e := newGatewayAuthEnv(t)
	e.applied()
	token := e.cluster.token(t, "apps")
	e.age()
	e.cluster.failObserve = true
	for range 3 {
		e.pass()
		e.restart()
	}
	e.wantState("apps", gatewayauth.StateApplied)
	e.wantHashes(token)
	if len(e.cluster.applied) != 1 {
		t.Errorf("%d writes, want one", len(e.cluster.applied))
	}
}

// Changed settings are lowered and written back: with the token in memory, or with a new one
// after a restart. A restart alone keeps the token.
//
//nolint:paralleltest // newGatewayAuthEnv replaces the default logger
func TestChangedSettingsAreWrittenBack(t *testing.T) {
	e := newGatewayAuthEnv(t)
	e.applied()
	token := e.cluster.token(t, "apps")
	e.restart()
	e.pass()
	e.wantState("apps", gatewayauth.StateApplied)
	if len(e.cluster.applied) != 1 {
		t.Fatalf("%d writes after a restart, want one", len(e.cluster.applied))
	}
	change := func() {
		auth := e.cluster.applied[len(e.cluster.applied)-1]
		auth.Port++
		if _, err := e.cluster.GatewayAuth.ApplyGatewayAuth(t.Context(), auth); err != nil {
			t.Fatal(err)
		}
	}

	change()
	e.pass()
	e.wantState("apps", gatewayauth.StatePending)
	restored := e.cluster.token(t, "apps")
	if restored == token {
		t.Fatal("no new token after a restart")
	}
	e.cluster.accept(t, "apps")
	e.pass()
	e.wantHashes(restored)

	change()
	e.pass()
	e.wantState("apps", gatewayauth.StatePending)
	if e.cluster.token(t, "apps") != restored || e.cluster.applied[len(e.cluster.applied)-1].Port != 8081 {
		t.Error("the settings were not written back with the token in memory")
	}
	e.wantHashes(restored)
}

// clusterAddress is in the error of a failed write; the saved reason does not show it.
const clusterAddress = "https://10.0.0.1:6443"

//nolint:paralleltest // newGatewayAuthEnv replaces the default logger
func TestAFailedWriteIsTriedAgain(t *testing.T) {
	e := newGatewayAuthEnv(t)
	e.ingressGateway("authenticated", "apps")
	e.cluster.failApply = true
	e.pass()
	e.pass()
	state, reason := e.record("apps")
	if state != "failed" || reason != "write the settings: the request to the cluster failed" {
		t.Errorf("record = %s %q", state, reason)
	}
	if !strings.Contains(e.logs.String(), clusterAddress) || !strings.Contains(e.logs.String(), "[redacted]") {
		t.Error("the error of the cluster is not logged")
	}
	if len(e.cluster.applied) != 2 || e.cluster.applied[0].Token != e.cluster.applied[1].Token || len(e.hashes()) != 1 {
		t.Fatal("the write was not tried again with the same token")
	}
	for _, text := range []string{reason, e.logs.String()} {
		if strings.Contains(text, string(e.cluster.applied[0].Token)) {
			t.Fatal("the token is shown")
		}
	}
	e.cluster.failApply = false
	e.pass()
	e.cluster.accept(t, "apps")
	e.pass()
	e.wantState("apps", gatewayauth.StateApplied)
}

//nolint:paralleltest // newGatewayAuthEnv replaces the default logger
func TestADeletedIngressGatewayAndAChangedGatewayLoseTheirSettings(t *testing.T) {
	e := newGatewayAuthEnv(t)
	id := e.applied()
	e.exec(`UPDATE ingress_gateways SET gateway_name = 'moved' WHERE id = $1`, id)
	e.pass()
	e.wantState("moved", gatewayauth.StatePending)
	if e.cluster.written("apps") || !e.cluster.written("moved") {
		t.Fatal("the settings did not follow the Gateway")
	}
	e.wantState("apps", "")

	e.exec(`DELETE FROM ingress_component_tokens`)
	e.exec(`DELETE FROM ingress_gateways WHERE id = $1`, id)
	e.pass()
	e.pass()
	if e.cluster.written("moved") {
		t.Fatal("the settings of a deleted ingress gateway are left")
	}
	e.wantState("moved", "")
}

//nolint:paralleltest // newGatewayAuthEnv replaces the default logger
func TestARouteKeepsTheSettingsOfAnUnusedGateway(t *testing.T) {
	e := newGatewayAuthEnv(t)
	id := e.applied()
	e.cluster.GatewayAuth.AddRoute("by-hand", fake.Parent{Name: "apps"})
	e.exec(`UPDATE ingress_gateways SET gateway_name = 'moved' WHERE id = $1`, id)
	e.pass()
	e.pass()
	if !e.cluster.written("apps") {
		t.Fatal("deleted with a route")
	}
	if state, reason := e.record("apps"); state != "pending" || !strings.Contains(reason, "by-hand") {
		t.Errorf("record = %s %q", state, reason)
	}
}

// A public ingress gateway that uses the Gateway next keeps its own routes; they do not keep the
// settings. A server without the lease deletes nothing.
//
//nolint:paralleltest // newGatewayAuthEnv replaces the default logger
func TestAGatewayTakenByAPublicIngressGatewayLosesItsSettings(t *testing.T) {
	e := newGatewayAuthEnv(t)
	id := e.applied()
	e.exec(`DELETE FROM ingress_component_tokens`)
	e.exec(`DELETE FROM ingress_gateways WHERE id = $1`, id)
	e.ingressGateway("public", "apps")
	e.publicFrontend("apps")
	e.exec(`UPDATE leases SET holder = 'worker-2'`)
	e.pass()
	e.pass()
	if !e.cluster.written("apps") {
		t.Fatal("deleted without the lease")
	}
	e.exec(`UPDATE leases SET holder = $1`, gatewayAuthHolder)
	e.pass()
	if e.cluster.written("apps") {
		t.Fatal("the settings are left")
	}
}

// Two ingress gateway groups swap their Gateways, the settings of the new Gateway of the
// authenticated one fail and a frontend of it moves to the public group. Its route still has the
// authenticated host on the Gateway the public group took, so the settings stay until the public
// address is written over it.
//
//nolint:paralleltest // newGatewayAuthEnv replaces the default logger
func TestARouteOfTheAuthenticatedHostKeepsTheSettingsOfAnUnusedGateway(t *testing.T) {
	e := newGatewayAuthEnv(t)
	authenticated := e.applied()
	public := e.ingressGateway("public", "open")
	frontend := e.publicFrontend("apps")
	e.route(frontend, "apps", "app.auth.example.com")
	e.previousAddress(frontend, "authenticated")
	e.exec(`UPDATE ingress_gateways SET gateway_name = 'swapping' WHERE id = $1`, authenticated)
	e.exec(`UPDATE ingress_gateways SET gateway_name = 'apps' WHERE id = $1`, public)
	e.exec(`UPDATE ingress_gateways SET gateway_name = 'open' WHERE id = $1`, authenticated)

	e.pass()
	e.exec(`UPDATE ingress_gateway_auths SET unused_since = now() - interval '2 minutes' WHERE unused_since IS NOT NULL`)
	e.pass()
	e.pass()
	if !e.cluster.written("apps") {
		t.Fatal("the settings of the authenticated address are deleted")
	}
	if state, reason := e.record("apps"); state != "pending" || !strings.Contains(reason, frontend.String()) {
		t.Errorf("record = %s %q", state, reason)
	}

	e.route(frontend, "apps", "app.example.com")
	e.pass()
	if e.cluster.written("apps") {
		t.Fatal("the settings are left")
	}
}

// The route of a public frontend is judged by its host name, whatever its previous address is.
//
//nolint:paralleltest // newGatewayAuthEnv replaces the default logger
func TestTheHostOfAPublicRouteDecidesTheSettingsOfAnUnusedGateway(t *testing.T) {
	for _, tc := range []struct {
		name string
		// previous is the purpose of the group of the previous address, empty for none.
		previous, host string
		kept           bool
	}{
		// The new address is refused, its port having no listener, and the frontend keeps its
		// previous one, which is on the new Gateway of the authenticated group.
		{name: "refused public address after an authenticated one", previous: "authenticated", host: "app.example.com"},
		{name: "after a public address", previous: "public", host: "app.example.com"},
		// Public, authenticated with its route written and not recorded, and public again.
		{name: "authenticated host left on the route", host: "app.auth.example.com", kept: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newGatewayAuthEnv(t)
			id := e.applied()
			e.exec(`DELETE FROM ingress_component_tokens`)
			e.exec(`DELETE FROM ingress_gateways WHERE id = $1`, id)
			e.ingressGateway("public", "apps")
			frontend := e.publicFrontend("apps")
			e.route(frontend, "apps", tc.host)
			if tc.previous != "" {
				e.previousAddress(frontend, tc.previous)
				e.exec(`UPDATE ingress_frontends SET state = 'failed', failure_reason = 'refused' WHERE id = $1`, frontend)
			}
			e.pass()
			e.pass()
			if e.cluster.written("apps") != tc.kept {
				t.Fatalf("the settings are kept = %v, want %v", !tc.kept, tc.kept)
			}
		})
	}
}

//nolint:paralleltest // newGatewayAuthEnv replaces the default logger
func TestOneFailureDoesNotStopTheOthers(t *testing.T) {
	e := newGatewayAuthEnv(t)
	e.ingressGateway("authenticated", "apps")
	e.authenticatedOf("other", "second")
	e.cluster.GatewayAuth.SetForeign("apps", "SecurityPolicy")
	e.pass()
	if state, reason := e.record("apps"); state != "failed" || reason == "" {
		t.Errorf("record = %s %q", state, reason)
	}
	if !e.cluster.written("second") {
		t.Fatal("the second Gateway has no settings")
	}
	e.restart()
	e.pass()
	e.pass()
	if got := len(e.hashes()); got != 3 {
		t.Errorf("%d hashes, want one token of each and one for the restart", got)
	}
}

//nolint:paralleltest // newGatewayAuthEnv replaces the default logger
func TestWithoutTheAPINothingIsWritten(t *testing.T) {
	e := newGatewayAuthEnv(t)
	e.build(gatewayauthjob.API{})
	e.ingressGateway("authenticated", "apps")
	e.pass()
	if state, reason := e.record("apps"); state != "failed" || !strings.Contains(reason, "Manager api") {
		t.Errorf("record = %s %q", state, reason)
	}
	if len(e.cluster.applied) != 0 || len(e.hashes()) != 0 {
		t.Fatal("something was written")
	}
}

//nolint:paralleltest // newGatewayAuthEnv replaces the default logger
func TestNothingIsDoneBeforeTheEnvironmentsAreRead(t *testing.T) {
	e := newGatewayAuthEnv(t)
	e.runtimes.notLoaded = true
	e.ingressGateway("authenticated", "apps")
	e.pass()
	e.wantState("apps", "")
	if e.cluster.observed != 0 || len(e.cluster.applied) != 0 || len(e.hashes()) != 0 {
		t.Fatal("something was done")
	}
}

// The runtime writes in the namespace of the environment: a Gateway of another one is not
// observed, written or deleted.
//
//nolint:paralleltest // newGatewayAuthEnv replaces the default logger
func TestAGatewayOfAnotherNamespaceIsNotTouched(t *testing.T) {
	e := newGatewayAuthEnv(t)
	id := e.applied()
	observed := e.cluster.observed
	e.runtimes.namespace = new("elsewhere")
	e.age()
	e.pass()
	if state, reason := e.record("apps"); state != "failed" || !strings.Contains(reason, "namespace") {
		t.Errorf("record = %s %q", state, reason)
	}
	e.exec(`DELETE FROM ingress_component_tokens`)
	e.exec(`DELETE FROM ingress_gateways WHERE id = $1`, id)
	e.pass()
	e.pass()
	if e.cluster.observed != observed || len(e.cluster.applied) != 1 || e.cluster.deletions != 0 {
		t.Fatalf("observed %d, written %d, deleted %d times", e.cluster.observed-observed, len(e.cluster.applied)-1, e.cluster.deletions)
	}
}

//nolint:paralleltest // newGatewayAuthEnv replaces the default logger
func TestAnUnavailableEnvironmentKeepsTheAppliedState(t *testing.T) {
	e := newGatewayAuthEnv(t)
	e.applied()
	e.runtimes.unavailable = true
	e.authenticatedOf("other", "second")
	e.pass()
	e.wantState("apps", gatewayauth.StateApplied)
	if state, reason := e.record("second"); state != "failed" || !strings.Contains(reason, "not available") {
		t.Errorf("record of a new Gateway = %s %q", state, reason)
	}
}

// After a request times out, the other Gateways of that environment wait for the next pass, and
// those of the other environments are kept.
//
//nolint:paralleltest // newGatewayAuthEnv replaces the default logger
func TestAnEnvironmentThatDoesNotAnswerIsAskedOnceAPass(t *testing.T) {
	e := newGatewayAuthEnv(t)
	e.timeout = time.Nanosecond
	e.restart()
	e.cluster.hang = true
	e.ingressGateway("authenticated", "apps")
	e.authenticatedOf("other", "second")
	healthy := &gatewayAuthCluster{FakeEnvironment: environment.NewFakeEnvironment("e2")}
	id := e.insert(`INSERT INTO execution_environments (name, kind) VALUES ('e2', 'fake') RETURNING id`)
	e.runtimes.clusters[entity.NewID[entity.ExecutionEnvironmentKind](id)] = healthy
	e.exec(`INSERT INTO ingress_gateways (ingress_gateway_group_id, execution_environment_id, kind, gateway_namespace, gateway_name)
		VALUES ((SELECT id FROM ingress_gateway_groups WHERE purpose = 'authenticated' AND is_default), $1, 'kubernetes', 'ns', 'third')`, id)
	for pass := 1; pass <= 2; pass++ {
		e.pass()
		if e.cluster.observed != pass {
			t.Fatalf("%d requests after %d passes, want one a pass", e.cluster.observed, pass)
		}
	}
	if !healthy.written("third") {
		t.Fatal("the other environment has no settings")
	}
}
