package app_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/deploymentgroup"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/reconcile"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
	workerhistory "github.com/lablup/backend.ai/internal/store/worker/history"
	leasestore "github.com/lablup/backend.ai/internal/store/worker/lease"
	"github.com/lablup/backend.ai/internal/worker/appwrite"
	"github.com/lablup/backend.ai/internal/worker/environment"
	deploymentmachine "github.com/lablup/backend.ai/internal/worker/machines/deployment"
)

const webUIOrigin = "https://webui.example.com"

// addressed is the harness with the deployment Machine that writes addresses to a fake
// environment.
type addressed struct {
	*harness
	env    *environment.FakeEnvironment
	router *environment.AppAddressRouter
	pass   func()
	// during runs inside the next write of an address.
	during func()
	// accept makes the fake cluster serve every address it is written.
	accept bool
	// silent makes the fake cluster write no status of a route it is written, as one with no
	// controller of the Gateway does.
	silent bool
	// answerAt, when set, makes the cluster serve a route from that read of it on.
	answerAt int
	// reads counts the reads of each route.
	reads map[uuid.UUID]int
	// reject, when set, has the cluster refuse the writes it reports.
	reject func(appaddress.Address) bool
	// failDelete fails the next delete of the route of a previous address.
	failDelete   error
	dep, cluster uuid.UUID

	mu sync.Mutex
	// applies counts the writes of each frontend.
	applies map[uuid.UUID]int
	// asked holds every address a write asked for.
	asked []appaddress.Address
}

func (a *addressed) count(frontend uuid.UUID) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.applies[frontend]++
}

func (a *addressed) ask(address appaddress.Address) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.asked = append(a.asked, address)
}

// calls returns how many times the frontend was written.
func (a *addressed) calls(frontend uuid.UUID) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.applies[frontend]
}

// read counts a read of the route of the frontend and reports whether the cluster serves it from
// this read on.
func (a *addressed) read(frontend uuid.UUID) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.reads[frontend]++
	return a.answerAt > 0 && a.reads[frontend] >= a.answerAt
}

func (a *addressed) ApplyEndpoint(ctx context.Context, _ *entity.ExecutionEnvironmentID, endpoint appaddress.Endpoint) (appaddress.Reply, error) {
	return a.router.ApplyEndpoint(ctx, nil, endpoint)
}

func (a *addressed) Synced(*entity.ExecutionEnvironmentID) bool { return a.router.Synced(nil) }

// addressOf is what the checks read of a route: its frontend, host name, Gateway and origins.
func addressOf(route appaddress.Route) appaddress.Address {
	namespace, name, _ := strings.Cut(string(route.Gateway), "/")
	return appaddress.Address{
		Frontend: route.Key.Frontend, Previous: route.Key.Previous, Hostname: route.Hostname,
		Gateway:        appaddress.Gateway{Namespace: namespace, Name: name, Port: route.ListenerPort},
		AllowedOrigins: route.AllowedOrigins,
	}
}

func (a *addressed) ApplyRoute(ctx context.Context, _ *entity.ExecutionEnvironmentID, route appaddress.Route) (appaddress.Reply, error) {
	address := addressOf(route)
	a.count(address.Frontend.UUID())
	a.ask(address)
	if f := a.during; f != nil {
		a.during = nil
		f()
	}
	if a.reject != nil && a.reject(address) {
		return appaddress.Reply{Rejected: true, Code: "invalid"}, nil
	}
	reply, err := a.router.ApplyRoute(ctx, nil, route)
	if err == nil && a.accept && !address.Previous {
		err = a.env.AppAddress.SetStatus(address.Frontend, appaddress.Status{State: appaddress.StateApplied})
	}
	if err == nil && a.silent && !address.Previous {
		err = a.env.AppAddress.SetStatus(address.Frontend,
			appaddress.Status{State: appaddress.StatePending, Reason: appaddress.ReasonNoRouteStatus})
	}
	return reply, err
}

func (a *addressed) ObserveRoutes(ctx context.Context, _ *entity.ExecutionEnvironmentID, routes []appaddress.RouteKey) ([]appaddress.RouteReport, error) {
	for _, key := range routes {
		if a.read(key.Frontend.UUID()) {
			if err := a.env.AppAddress.SetStatus(key.Frontend, appaddress.Status{State: appaddress.StateApplied}); err != nil {
				return nil, err
			}
		}
	}
	return a.router.ObserveRoutes(ctx, nil, routes)
}

func (a *addressed) DeleteRoute(ctx context.Context, _ *entity.ExecutionEnvironmentID, route appaddress.RouteKey) error {
	if err := a.failDelete; err != nil {
		a.failDelete = nil
		return err
	}
	return a.router.DeleteRoute(ctx, nil, route)
}

// newAddressed makes a ready deployment of two serving replicas whose resource group is of a
// cluster.
func newAddressed(t *testing.T) *addressed {
	t.Helper()
	h := newHarness(t)
	env := environment.NewFakeEnvironment("default")
	reg, err := environment.NewRegistry(environment.Options{Concurrency: 1}, env, environment.FakeFactory{})
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.Sync(h.ctx, nil); err != nil {
		t.Fatal(err)
	}
	a := &addressed{harness: h, env: env, router: environment.NewAppAddressRouter(reg), accept: true, cluster: uuid.Must(uuid.NewV7()), applies: map[uuid.UUID]int{}, reads: map[uuid.UUID]int{}}
	m, err := deploymentmachine.New(h.store, a.options())
	if err != nil {
		t.Fatal(err)
	}
	a.pass = func() { runMachine(h, m) }
	h.exec(`UPDATE resource_groups SET execution_environment_id = $2 WHERE id = $1`, h.rg, a.cluster)
	a.dep = h.newDeployed(deployment.StrategyRolling, `{}`, 2).id
	return a
}

// options reads a route the cluster has not answered for twice more, at once.
func (a *addressed) options() deploymentmachine.Options {
	writer, err := appwrite.New(appwrite.Options{Addresses: a, WebUIOrigins: []string{webUIOrigin},
		RereadAfter: time.Millisecond, RereadFor: 3 * time.Millisecond})
	if err != nil {
		a.t.Fatal(err)
	}
	return deploymentmachine.Options{AddressWriter: writer}
}

// publish gives the deployment a frontend in a new ingress gateway group of the purpose and domain.
func (a *addressed) publish(purpose, domain string) (uuid.UUID, uuid.UUID) {
	frontend := a.frontend(a.dep)
	group := a.scan(`INSERT INTO ingress_gateway_groups (name, purpose, network, wildcard_domain)
		VALUES ($1, $2, 'external', NULLIF($3, '')) RETURNING id`, "g"+tail(), purpose, domain)
	a.exec(`UPDATE ingress_frontends SET ingress_gateway_group_id = $2 WHERE id = $1`, frontend, group)
	return frontend, group
}

func (a *addressed) ingressGateway(group uuid.UUID) uuid.UUID {
	id := a.scan(`INSERT INTO ingress_gateways (ingress_gateway_group_id, execution_environment_id, kind, gateway_namespace, gateway_name)
		VALUES ($1, $2, 'kubernetes', 'bai', $3) RETURNING id`, group, a.cluster, "gw"+tail())
	a.exec(`INSERT INTO virtual_entities (entity_type, entity_id) VALUES ('ingress_gateway', $1)`, id)
	return id
}

func (a *addressed) extAuthz(ingressGateway uuid.UUID, state string) {
	a.exec(`INSERT INTO ingress_gateway_auths (execution_environment_id, gateway_namespace, gateway_name, ingress_gateway_id, token_hash, state)
		SELECT execution_environment_id, gateway_namespace, gateway_name, id, sha256('x'), $2 FROM ingress_gateways WHERE id = $1
		ON CONFLICT (execution_environment_id, gateway_namespace, gateway_name) DO UPDATE SET state = $2`, ingressGateway, state)
}

func (a *addressed) pend(frontend uuid.UUID) {
	// As whatever pends a frontend does.
	a.exec(`UPDATE ingress_frontends SET state = 'pending', failure_reason = NULL WHERE id = $1`, frontend)
}

// due moves the last try of the frontend past the recheck time.
func (a *addressed) due(frontend uuid.UUID) {
	a.exec(`UPDATE ingress_frontends SET updated_at = now() - interval '1 hour' WHERE id = $1`, frontend)
}

func (a *addressed) wantAddress(frontend uuid.UUID, state, url, reason string) {
	a.t.Helper()
	got := a.text(`SELECT concat_ws('|', state, coalesce(url, ''), coalesce(failure_reason, '')) FROM ingress_frontends WHERE id = $1`, frontend)
	if want := state + "|" + url + "|" + reason; got != want {
		a.t.Fatalf("frontend = %q, want %q", got, want)
	}
}

func (a *addressed) written(frontend uuid.UUID) (appaddress.Address, bool) {
	return a.env.AppAddress.Address(entity.NewFieldID[ingressfrontend.Kind](frontend))
}

func (a *addressed) weights(frontend uuid.UUID) []int32 {
	address, _ := a.written(frontend)
	var out []int32
	for _, g := range address.Groups {
		out = append(out, g.Weight)
	}
	slices.Sort(out)
	return out
}

func TestAnAddressIsWrittenAndFollowsItsNamePortAndRatio(t *testing.T) {
	t.Parallel()
	a := newAddressed(t)
	frontend, group := a.publish("public", "apps.example.com")
	a.ingressGateway(group)
	name := a.text(`SELECT subdomain FROM ingress_frontends WHERE id = $1`, frontend)

	a.accept = false
	a.pass()
	a.wantAddress(frontend, "pending", "", "not accepted yet")

	a.accept = true
	a.due(frontend)
	a.pass()
	url := "https://" + name + ".apps.example.com"
	a.wantAddress(frontend, "applied", url, "")
	address, _ := a.written(frontend)
	if len(address.AllowedOrigins) != 0 || address.Gateway.Port != 443 {
		t.Fatalf("written = %+v", address)
	}

	a.exec(`UPDATE ingress_frontends SET subdomain = 'renamed', port = 8443, state = 'pending' WHERE id = $1`, frontend)
	a.pass()
	a.wantAddress(frontend, "applied", "https://renamed.apps.example.com:8443", "")

	// A group with no replica to receive requests takes none while another has one.
	sessions := a.scan(`INSERT INTO session_groups (project_id, owner_user_id, placement_direction, placement_enforcement)
		VALUES ($1, $2, 'spread', 'preferred') RETURNING id`, a.proj, a.owner)
	empty := a.scan(`INSERT INTO replica_groups (deployment_id, session_group_id, traffic_weight, state, state_changed_at)
		VALUES ($1, $2, 40, 'ready', now()) RETURNING id`, a.dep, sessions)
	a.pend(frontend)
	a.pass()
	if got := a.weights(frontend); !slices.Equal(got, []int32{0, 100}) {
		t.Fatalf("weights = %v, want [0 100]", got)
	}
	a.exec(`UPDATE replicas SET traffic = 'inactive' WHERE deployment_id = $1`, a.dep)
	a.pend(frontend)
	a.pass()
	if got := a.weights(frontend); !slices.Equal(got, []int32{40, 100}) {
		t.Fatalf("weights with no receiving replica = %v, want [40 100] (group %s)", got, empty)
	}
}

func TestAnAddressWithNoIngressGatewayOrDomainFailsUntilItIsPending(t *testing.T) {
	t.Parallel()
	a := newAddressed(t)
	noIngressGateway, group := a.publish("public", "a.example.com")
	a.pass()
	a.wantAddress(noIngressGateway, "failed", "", "the cluster has no ingress gateway of the ingress gateway group")

	a.ingressGateway(group)
	a.pass()
	a.wantAddress(noIngressGateway, "failed", "", "the cluster has no ingress gateway of the ingress gateway group")
	a.pend(noIngressGateway)
	a.pass()
	if _, ok := a.written(noIngressGateway); !ok {
		t.Fatal("the address is not written after the frontend is pending again")
	}

	a.exec(`UPDATE ingress_gateway_groups SET wildcard_domain = NULL WHERE id = $1`, group)
	url := a.text(`SELECT url FROM ingress_frontends WHERE id = $1`, noIngressGateway)
	a.pend(noIngressGateway)
	a.pass()
	a.wantAddress(noIngressGateway, "failed", url, "the ingress gateway group has no domain")
}

func TestAnAuthenticatedAddressWaitsForTheExtAuthzSettings(t *testing.T) {
	t.Parallel()
	a := newAddressed(t)
	frontend, group := a.publish("authenticated", "auth.example.com")
	ingressGateway := a.ingressGateway(group)
	const waiting = "the ext_authz settings of the ingress gateway are not applied"
	for _, state := range []string{"", "pending", "failed"} {
		if state != "" {
			a.extAuthz(ingressGateway, state)
			a.due(frontend)
		}
		a.pass()
		a.wantAddress(frontend, "pending", "", waiting)
		if _, ok := a.written(frontend); ok {
			t.Fatalf("the route is written with the settings %q", state)
		}
	}

	a.extAuthz(ingressGateway, "applied")
	a.due(frontend)
	a.pass()
	name := a.text(`SELECT subdomain FROM ingress_frontends WHERE id = $1`, frontend)
	a.wantAddress(frontend, "applied", "https://"+name+".auth.example.com", "")
	if address, _ := a.written(frontend); !slices.Equal(address.AllowedOrigins, []string{webUIOrigin}) {
		t.Fatalf("allowed origins = %v", address.AllowedOrigins)
	}
}

func TestARatioThatChangesDuringAWriteIsWrittenAgain(t *testing.T) {
	t.Parallel()
	a := newAddressed(t)
	frontend, group := a.publish("public", "b.example.com")
	a.ingressGateway(group)
	// Another writer has applied the new ratio by the time the old one is recorded.
	a.during = func() {
		a.exec(`UPDATE replica_groups SET traffic_weight = 70 WHERE deployment_id = $1`, a.dep)
		a.applied(frontend)
	}
	a.pass()
	a.wantAddress(frontend, "pending", "", "")

	a.pass()
	if got := a.weights(frontend); !slices.Equal(got, []int32{70}) {
		t.Fatalf("weights = %v, want [70]", got)
	}
	if got := a.text(`SELECT state FROM ingress_frontends WHERE id = $1`, frontend); got != "applied" {
		t.Fatalf("state = %s, want applied", got)
	}
}

func TestAnUnreachedClusterIsTriedAgainAndARefusedAddressIsNot(t *testing.T) {
	t.Parallel()
	a := newAddressed(t)
	a.retry = true
	frontend, group := a.publish("public", "c.example.com")
	a.ingressGateway(group)

	a.env.AppAddress.FailNext(errors.New("connection refused"))
	a.pass()
	a.wantAddress(frontend, "pending", "", "the request to the cluster failed")
	a.exec(`UPDATE transition_history SET updated_at = now() + interval '1 hour' WHERE target_id = $1`, a.dep)
	a.pass() // within the backoff
	a.wantAddress(frontend, "pending", "", "the request to the cluster failed")

	a.exec(`UPDATE transition_history SET updated_at = now() - interval '1 hour' WHERE target_id = $1`, a.dep)
	a.pass()
	if got := a.text(`SELECT state FROM ingress_frontends WHERE id = $1`, frontend); got != "applied" {
		t.Fatalf("state after the backoff = %s, want applied", got)
	}

	url := a.text(`SELECT url FROM ingress_frontends WHERE id = $1`, frontend)
	a.accept = false
	a.exec(`UPDATE ingress_frontends SET subdomain = 'refused', state = 'pending' WHERE id = $1`, frontend)
	a.pass()
	if err := a.env.AppAddress.SetStatus(entity.NewFieldID[ingressfrontend.Kind](frontend),
		appaddress.Status{State: appaddress.StateRefused, Reason: "NotAllowedByListeners"}); err != nil {
		t.Fatal(err)
	}
	a.pend(frontend)
	a.pass()
	a.wantAddress(frontend, "failed", url, "the cluster refused the address: NotAllowedByListeners")
}

func TestAWriteThatWasNotRecordedIsDoneAgain(t *testing.T) {
	t.Parallel()
	a := newAddressed(t)
	frontend, group := a.publish("public", "d.example.com")
	a.ingressGateway(group)
	// The worker stops between the write and its record.
	target, ok, err := a.store.AddressTarget(a.ctx, entity.NewFieldID[ingressfrontend.Kind](frontend))
	if err != nil || !ok {
		t.Fatalf("target = %v, %v", ok, err)
	}
	plan := target.Plan()
	for _, endpoint := range plan.Address.Endpoints() {
		if _, err := a.ApplyEndpoint(a.ctx, plan.EnvironmentID, endpoint); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := a.ApplyRoute(a.ctx, plan.EnvironmentID, plan.Address.Route()); err != nil {
		t.Fatal(err)
	}
	a.wantAddress(frontend, "pending", "", "")

	a.pass()
	a.wantAddress(frontend, "applied", plan.URL, "")
}

// run starts a worker with the deployment Machine alone, which scans at once and then, within
// a test, only at a notification it is sent.
func (a *addressed) run(batch int) chan<- worker.Notification {
	t := a.t
	t.Helper()
	leases, err := leasestore.New(a.pool)
	if err != nil {
		t.Fatal(err)
	}
	failures, err := workerhistory.New(a.pool)
	if err != nil {
		t.Fatal(err)
	}
	notes := make(chan worker.Notification, 1)
	notes <- worker.Notification{Connected: true}
	w, err := reconcile.NewWorker(reconcile.Config{Holder: "address-" + tail(), LeaseTTL: 5 * time.Second},
		reconcile.Deps{Leases: leases, Notifications: notes, Failures: failures, Clock: reconcile.SystemClock{}})
	if err != nil {
		t.Fatal(err)
	}
	m, err := deploymentmachine.New(a.store, a.options())
	if err != nil {
		t.Fatal(err)
	}
	opts := reconcile.Options{Workers: 1, Batch: batch, Backoff: reconcile.Backoff{Base: time.Second, Max: time.Minute},
		PollInterval: time.Hour, PollSlack: 6 * time.Minute, ScanGap: 10 * time.Millisecond}
	if err := reconcile.Register(w, m, opts); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		// t.Context ends before the cleanup runs.
		_ = w.Run(t.Context())
	}()
	t.Cleanup(func() {
		<-done
	})
	return notes
}

// An applied deployment is not kept out of the candidates for the poll interval, so a ratio that
// changes after it is written at the next wake-up.
func TestAnAppliedAddressIsWrittenAgainAtOnce(t *testing.T) {
	t.Parallel()
	a := newAddressed(t)
	frontend, group := a.publish("public", "e.example.com")
	a.ingressGateway(group)

	notes := a.run(10)
	applied := func(weight int32) func() bool {
		return func() bool {
			return a.text(`SELECT state FROM ingress_frontends WHERE id = $1`, frontend) == "applied" &&
				slices.Equal(a.weights(frontend), []int32{weight})
		}
	}
	waitUntil(t, "the address to be applied", applied(100))

	a.exec(`UPDATE replica_groups SET traffic_weight = 70 WHERE deployment_id = $1`, a.dep)
	a.pend(frontend)
	notes <- worker.Notification{Type: deployment.Type()}
	waitUntil(t, "the new ratio to be applied", applied(70))
}

func TestARatioThatChangesWhileTheClusterHasNotAnsweredIsWrittenAtTheNextWakeUp(t *testing.T) {
	t.Parallel()
	a := newAddressed(t)
	a.accept = false
	frontend, group := a.publish("public", "f.example.com")
	a.ingressGateway(group)
	written := func(weight int32) func() bool {
		return func() bool {
			return a.text(`SELECT coalesce(failure_reason, '') FROM ingress_frontends WHERE id = $1`, frontend) != "" &&
				slices.Equal(a.weights(frontend), []int32{weight})
		}
	}
	notes := a.run(10)
	waitUntil(t, "the address to be written", written(100))

	a.exec(`UPDATE replica_groups SET traffic_weight = 70 WHERE deployment_id = $1`, a.dep)
	a.pend(frontend)
	notes <- worker.Notification{Type: deployment.Type()}
	waitUntil(t, "the new ratio to be written", written(70))
}

func TestAWaitingAddressIsNotReadAgainUntilTheRecheckTime(t *testing.T) {
	t.Parallel()
	a := newAddressed(t)
	waiting, _ := a.publish("public", "g.example.com")
	a.exec(`UPDATE ingress_frontends SET failure_reason = 'not accepted yet' WHERE id = $1`, waiting)
	old := a.dep
	a.dep = a.newDeployed(deployment.StrategyRolling, `{}`, 1).id
	a.publish("public", "h.example.com")
	candidates := func(limit int) []uuid.UUID {
		t.Helper()
		ids, err := a.store.AddressCandidates(a.ctx, deployment.StateReady, deployment.Scan[entity.DeploymentKind]{Limit: limit})
		if err != nil {
			t.Fatal(err)
		}
		out := make([]uuid.UUID, 0, len(ids))
		for _, id := range ids {
			out = append(out, id.UUID())
		}
		return out
	}

	if got := candidates(10); !slices.Equal(got, []uuid.UUID{a.dep}) {
		t.Fatalf("candidates = %v, want %s alone", got, a.dep)
	}
	a.exec(`UPDATE ingress_frontends SET updated_at = now() - interval '1 hour' WHERE id = $1`, waiting)
	// The one not tried comes before the one tried longest ago.
	if got := candidates(10); !slices.Equal(got, []uuid.UUID{a.dep, old}) {
		t.Fatalf("candidates = %v, want %s then %s", got, a.dep, old)
	}
}

func TestAWakeUpReadsNoWaitingAddressAgain(t *testing.T) {
	t.Parallel()
	a := newAddressed(t)
	a.accept = false
	first, group := a.publish("public", "i.example.com")
	a.ingressGateway(group)
	another := func(domain string) uuid.UUID {
		a.dep = a.newDeployed(deployment.StrategyRolling, `{}`, 1).id
		frontend, group := a.publish("public", domain)
		a.ingressGateway(group)
		return frontend
	}
	waiting := []uuid.UUID{first, another("j.example.com"), another("k.example.com")}
	tried := func(frontend uuid.UUID) func() bool {
		return func() bool {
			return a.text(`SELECT coalesce(failure_reason, '') FROM ingress_frontends WHERE id = $1`, frontend) != ""
		}
	}
	notes := a.run(10)
	for _, frontend := range waiting {
		waitUntil(t, "the address to be written", tried(frontend))
	}

	// A scan after the wake-up writes the new one. The second shows that the batch of that scan
	// is done, as one routine applies them in turn.
	for _, domain := range []string{"l.example.com", "m.example.com"} {
		next := another(domain)
		notes <- worker.Notification{Type: deployment.Type()}
		waitUntil(t, "the new address to be written", tried(next))
	}
	for _, frontend := range waiting {
		if n := a.calls(frontend); n != 1 {
			t.Errorf("frontend %s was written %d times, want 1", frontend, n)
		}
	}
}

func TestMoreDeploymentsThanAScanTakesAreWrittenWithoutThePoll(t *testing.T) {
	t.Parallel()
	a := newAddressed(t)
	var frontends []uuid.UUID
	for i := range 5 {
		if i > 0 {
			a.dep = a.newDeployed(deployment.StrategyRolling, `{}`, 1).id
		}
		frontend, group := a.publish("public", fmt.Sprintf("n%d.example.com", i))
		a.ingressGateway(group)
		frontends = append(frontends, frontend)
	}
	a.forward(a.run(2))
	for _, frontend := range frontends {
		waitUntil(t, "the address to be applied", func() bool {
			return a.text(`SELECT state FROM ingress_frontends WHERE id = $1`, frontend) == "applied"
		})
	}
}

// forward sends the wake-ups of the store to the worker, as the listener of the process does.
func (a *addressed) forward(notes chan<- worker.Notification) {
	t := a.t
	t.Helper()
	conn, err := a.pool.Acquire(a.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(a.ctx, `LISTEN `+pgx.Identifier{wakeup.Channel}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	received, sent := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(received)
		for {
			n, err := conn.Conn().WaitForNotification(t.Context())
			if err != nil {
				return
			}
			select {
			case notes <- worker.Notification{Type: entity.Type(n.Payload)}:
			case <-t.Context().Done():
				return
			}
		}
	}()
	go func() {
		defer close(sent)
		_ = a.wake.Run(t.Context())
	}()
	t.Cleanup(func() {
		<-received
		<-sent
		conn.Release()
	})
}

func TestAWriteOfOneFrontendDoesNotPutOffTheRecheckOfAnother(t *testing.T) {
	t.Parallel()
	a := newAddressed(t)
	waiting, group := a.publish("public", "p.example.com")
	a.ingressGateway(group)
	a.exec(`UPDATE ingress_frontends SET failure_reason = 'not accepted yet', updated_at = now() + interval '1 hour'
		WHERE id = $1`, waiting)
	read := func() string {
		return a.text(`SELECT updated_at::text FROM ingress_frontends WHERE id = $1`, waiting)
	}
	before := read()
	ingress := a.scan(`SELECT ingress_id FROM ingress_frontends WHERE id = $1`, waiting)
	// A backend has one frontend in a group.
	second := a.scan(`INSERT INTO ingress_gateway_groups (name, purpose, network, wildcard_domain)
		VALUES ($1, 'public', 'external', 'r.example.com') RETURNING id`, "g"+tail())
	a.ingressGateway(second)
	other := a.scan(`INSERT INTO ingress_frontends (ingress_id, ingress_gateway_group_id, subdomain, port)
		VALUES ($1, $2, $3, 443) RETURNING id`, ingress, second, "a"+tail())

	a.pass()
	if n := a.calls(other); n != 1 {
		t.Fatalf("the pending frontend was written %d times, want 1", n)
	}
	if n := a.calls(waiting); n != 0 || read() != before {
		t.Fatalf("the waiting frontend was written %d times and tried at %s, want none and %s", n, read(), before)
	}
}

func TestARecordThatLeavesAFrontendNotTriedWakesTheMachine(t *testing.T) {
	t.Parallel()
	a := newAddressed(t)
	_, group := a.publish("public", "q.example.com")
	a.ingressGateway(group)
	// The ratio changes during the write, so the record leaves the frontend not tried.
	a.during = func() {
		a.exec(`UPDATE replica_groups SET traffic_weight = 70 WHERE deployment_id = $1`, a.dep)
	}
	notes := make(chan worker.Notification, 8)
	a.forward(notes)
	a.pass()
	waitUntil(t, "the wake-up of the deployments", func() bool {
		select {
		case n := <-notes:
			return n.Type == deployment.Type()
		default:
			return false
		}
	})
}

// drain returns the types of the wake-ups sent up to now. It waits for one mark after another, so
// that the second is sent in a later flush than every mark made before the call.
func (a *addressed) drain(notes <-chan worker.Notification) []entity.Type {
	a.t.Helper()
	var got []entity.Type
	for _, barrier := range []entity.Type{"barrier-one", "barrier-two"} {
		a.wake.Notify(barrier)
		waitUntil(a.t, "the barrier "+string(barrier), func() bool {
			select {
			case n := <-notes:
				got = append(got, n.Type)
				return n.Type == barrier
			default:
				return false
			}
		})
	}
	return got
}

func TestARecordThatChangesTheURLWakesTheDeploymentGroups(t *testing.T) {
	t.Parallel()
	a := newAddressed(t)
	a.accept = true
	frontend, group := a.publish("public", "u.example.com")
	a.ingressGateway(group)
	notes := make(chan worker.Notification, 64)
	a.forward(notes)
	a.pass()
	if got := a.drain(notes); !slices.Contains(got, deploymentgroup.Kind{}.Type()) {
		t.Fatalf("wake-ups of the first address = %v, want the deployment groups", got)
	}

	// Written again, the address is the same.
	a.exec(`UPDATE ingress_frontends SET state = 'pending' WHERE id = $1`, frontend)
	a.due(frontend)
	before := a.calls(frontend)
	a.pass()
	if a.calls(frontend) == before {
		t.Fatal("the address was not written again")
	}
	if got := a.drain(notes); slices.Contains(got, deploymentgroup.Kind{}.Type()) {
		t.Fatalf("wake-ups of an unchanged address = %v, want none of the deployment groups", got)
	}
}
