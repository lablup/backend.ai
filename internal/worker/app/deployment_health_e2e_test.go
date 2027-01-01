package app_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/domain/sessiontemplate"
	"github.com/lablup/backend.ai/internal/routine"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
	workerdeployment "github.com/lablup/backend.ai/internal/store/worker/deployment"
	"github.com/lablup/backend.ai/internal/worker/environment"
	replicamachine "github.com/lablup/backend.ai/internal/worker/machines/replica"
)

// health is the harness with the replica Machine that reads the health of a fake environment.
type health struct {
	*harness
	env     *environment.FakeEnvironment
	observe func()
	// keeping is observe with the skip of the label Actions kept.
	keeping func()
}

func newHealth(t *testing.T) *health {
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
	m, err := replicamachine.New(h.store, environment.NewSessionRouter(reg), environment.NewAppAddressRouter(reg))
	if err != nil {
		t.Fatal(err)
	}
	asked := map[string][]entity.RuntimeID{}
	return &health{harness: h, env: env, observe: func() { runMachine(h, m) }, keeping: func() { runKeeping(h, m, asked) }}
}

// checked gives the revision a health check.
func (h *health) checked(revision uuid.UUID) {
	h.exec(`UPDATE deployment_revisions SET health_check_port = 8000, health_check_path = '/health', health_check_interval = 1,
		health_check_max_retries = 3, health_check_initial_delay = 0, health_check_max_wait_time = 5,
		health_check_expected_status_code = 200 WHERE id = $1`, revision)
}

// kernels gives each replica of the deployment whose session has none the kernel that serves
// it, in the fake environment, and returns their names.
func (h *health) kernels(dep uuid.UUID) []string {
	h.t.Helper()
	agent := h.scan(`INSERT INTO agents (name, resource_group_id, version, architecture) VALUES ('agent-'||gen_random_uuid()::text, $1, '1', 'x86_64') RETURNING id`, h.rg)
	var names []string
	for h.count(`SELECT count(*) FROM sessions s JOIN replicas r ON r.id = s.replica_id
		WHERE r.deployment_id = $1 AND r.state = 'running' AND NOT EXISTS (SELECT 1 FROM kernels k WHERE k.session_id = s.id)`, dep) > 0 {
		kernel := h.scan(`WITH s AS (SELECT s.id FROM sessions s JOIN replicas r ON r.id = s.replica_id
				WHERE r.deployment_id = $1 AND r.state = 'running' AND NOT EXISTS (SELECT 1 FROM kernels k WHERE k.session_id = s.id) LIMIT 1),
			g AS (INSERT INTO kernel_groups (id, session_id, role, replica_count, image_name, architecture)
				SELECT gen_random_uuid(), s.id, 'main', 1, 'img', 'x86_64' FROM s RETURNING id, session_id)
			INSERT INTO kernels (id, session_id, kernel_group_id, cluster_idx, local_rank, cluster_hostname, agent_id, state, state_changed_at, updated_at)
			SELECT gen_random_uuid(), g.session_id, g.id, 1, 0, 'main1', $2, 'running', now(), now() FROM g RETURNING id`, dep, agent)
		request := session.KernelRequest{Name: kernel.String(), ClusterRole: sessiontemplate.MainRole, HealthCheck: &session.HealthCheck{Port: 8000}}
		if _, err := h.env.Kernel.CreateKernel(h.ctx, request); err != nil {
			h.t.Fatal(err)
		}
		names = append(names, kernel.String())
	}
	return names
}

// set reports the health of the kernels and reads it.
func (h *health) set(to session.KernelHealth, kernels ...string) {
	h.t.Helper()
	for _, k := range kernels {
		if err := h.env.Kernel.SetHealth(k, to); err != nil {
			h.t.Fatal(err)
		}
	}
	h.observe()
}

// deployWithCheck makes a deployment of three running replicas of a revision with a health
// check that has not answered, each with its kernel.
func (h *health) deployWithCheck() (deployed, []string) {
	h.t.Helper()
	d := h.newDeployed(deployment.StrategyRolling, `{}`, 0)
	h.checked(d.current)
	h.settle(true, func() bool {
		return h.count(`SELECT count(*) FROM replicas WHERE deployment_id = $1 AND state = 'running'`, d.id) == 3
	})
	return d, h.kernels(d.id)
}

// traffic counts the replicas of the deployment that take traffic.
func (h *health) traffic(dep uuid.UUID) int {
	return h.count(`SELECT count(*) FROM replicas WHERE deployment_id = $1 AND state = 'running' AND traffic = 'active'`, dep)
}

func (h *health) states(dep uuid.UUID, state string) int {
	return h.count(`SELECT count(*) FROM runtime_objects o JOIN replicas r ON r.id = o.target_id
		WHERE r.deployment_id = $1 AND o.external_kind = 'health_check' AND o.observed_state = $2`, dep, state)
}

func (h *health) objects(dep uuid.UUID) int {
	return h.count(`SELECT count(*) FROM runtime_objects o JOIN replicas r ON r.id = o.target_id
		WHERE r.deployment_id = $1 AND o.external_kind = 'health_check'`, dep)
}

func TestTheHealthOfARunningReplicaIsRecordedWhenItChanges(t *testing.T) {
	t.Parallel()
	h := newHealth(t)
	d, kernels := h.deployWithCheck()
	written := func() string {
		return h.text(`SELECT string_agg(o.observed_at::text, ',' ORDER BY o.id) FROM runtime_objects o
			JOIN replicas r ON r.id = o.target_id WHERE r.deployment_id = $1`, d.id)
	}
	h.observe()
	if n := h.states(d.id, "unhealthy"); n != 3 {
		t.Fatalf("unhealthy replicas before an answer = %d, want 3", n)
	}
	before := written()
	h.observe()
	if after := written(); after != before {
		t.Errorf("an unchanged health was written again: %s, then %s", before, after)
	}
	h.set(session.KernelHealthy, kernels[0])
	if n := h.states(d.id, "healthy"); n != 1 {
		t.Fatalf("healthy replicas after an answer = %d, want 1", n)
	}
	h.set(session.KernelUnhealthy, kernels[0])
	if n := h.states(d.id, "unhealthy"); n != 3 {
		t.Fatalf("unhealthy replicas after the failures = %d, want 3", n)
	}
	h.set(session.KernelHealthy, kernels[0])
	h.env.Kernel.Disappear(kernels[0])
	h.observe()
	if h.states(d.id, "healthy") != 1 {
		t.Error("a replica with no report lost its health state")
	}
	if n := h.traffic(d.id); n != 1 {
		t.Errorf("replicas that serve = %d, want 1: a replica with no report keeps its traffic", n)
	}
}

// queries counts the queries of a pool.
type queries struct{ n int }

func (q *queries) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	q.n++
	return ctx
}

func (q *queries) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func TestReportsThatChangeNothingTakeTheSameQueriesForAnyNumberOfReplicas(t *testing.T) {
	t.Parallel()
	h := newHealth(t)
	d, _ := h.deployWithCheck()
	h.observe()

	counted := &queries{}
	config := h.pool.Config()
	config.ConnConfig.Tracer = counted
	pool, err := pgxpool.NewWithConfig(h.ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	wake, err := wakeup.New(pool, wakeup.Options{})
	if err != nil {
		t.Fatal(err)
	}
	store, err := workerdeployment.New(pool, wake, workerdeployment.Collaborators{Sessions: fakeSessions{}}, workerdeployment.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var ids []deployment.ReplicaID
	reports := map[deployment.ReplicaID]session.KernelHealthReport{}
	rows, err := h.pool.Query(h.ctx, `SELECT id FROM replicas WHERE deployment_id = $1`, d.id)
	if err != nil {
		t.Fatal(err)
	}
	found, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range found {
		id := entity.NewID[deployment.ReplicaKind](r)
		ids = append(ids, id)
		reports[id] = session.KernelHealthReport{Health: session.KernelUnhealthy, At: time.Now()}
	}
	record := func(n int) int {
		counted.n = 0
		if err := store.RecordHealth(h.ctx, ids[:n], reports); err != nil {
			t.Fatal(err)
		}
		return counted.n
	}
	if one, three := record(1), record(3); one != three {
		t.Errorf("queries for one replica = %d, for three = %d, want the same", one, three)
	}
}

func TestTheReplicasOfARevisionWithNoHealthCheckAreNotObserved(t *testing.T) {
	t.Parallel()
	h := newHealth(t)
	d := h.newDeployed(deployment.StrategyRolling, `{}`, 0)
	h.settle(true, func() bool { return h.depState(d.id) == "ready" })
	h.observe()
	if n := h.count(`SELECT count(*) FROM runtime_objects o JOIN replicas r ON r.id = o.target_id
		WHERE r.deployment_id = $1 AND o.observed_state IS NOT NULL`, d.id); n != 0 {
		t.Fatalf("observed replicas = %d, want 0", n)
	}
}

func TestATerminatedReplicaHasNoHealthCheck(t *testing.T) {
	t.Parallel()
	for name, force := range map[string]string{"stepped": "NULL", "forced": "now()"} {
		t.Run(name, func(t *testing.T) {
			h := newHealth(t)
			d, _ := h.deployWithCheck()
			h.observe()
			if n := h.objects(d.id); n != 3 {
				t.Fatalf("health check objects = %d, want 3", n)
			}
			h.exec(`UPDATE deployments SET desired_state = 'terminated', force_requested_at = `+force+` WHERE id = $1`, d.id)
			h.settle(false, func() bool { return h.depState(d.id) == "terminated" })
			h.observe()
			if n := h.objects(d.id); n != 0 {
				t.Fatalf("health check objects of the terminated replicas = %d, want 0", n)
			}
		})
	}
}

func TestADeploymentWithAHealthCheckIsReadyAfterItsAppIsHealthy(t *testing.T) {
	t.Parallel()
	h := newHealth(t)
	d, kernels := h.deployWithCheck()
	h.observe()
	for range 5 {
		h.round(true)
	}
	if got, n := h.depState(d.id), h.traffic(d.id); got != "deploying" || n != 0 {
		t.Fatalf("before an answer the deployment is %s with %d replicas that serve", got, n)
	}
	h.set(session.KernelHealthy, kernels[:2]...)
	for range 5 {
		h.round(true)
	}
	if got, n := h.depState(d.id), h.traffic(d.id); got != "deploying" || n != 2 {
		t.Fatalf("with one replica not healthy the deployment is %s with %d replicas that serve", got, n)
	}
	h.set(session.KernelHealthy, kernels[2])
	h.settle(true, func() bool { return h.depState(d.id) == "ready" })
}

func TestAnUnhealthyReplicaLeavesTheTrafficAndComesBack(t *testing.T) {
	t.Parallel()
	h := newHealth(t)
	d, kernels := h.deployWithCheck()
	h.set(session.KernelHealthy, kernels...)
	h.settle(true, func() bool { return h.depState(d.id) == "ready" })
	receives := func() bool {
		got, ok := h.env.AppAddress.Replica(kernels[0])
		return ok && got.Receiving
	}
	for _, c := range []struct {
		to      session.KernelHealth
		serving int
	}{{session.KernelUnhealthy, 2}, {session.KernelHealthy, 3}} {
		h.set(c.to, kernels[0])
		for range 3 {
			h.round(true)
		}
		if n := h.traffic(d.id); n != c.serving || receives() != (c.to == session.KernelHealthy) {
			t.Fatalf("%s: replicas that serve = %d, the Pod receives %v", c.to, n, receives())
		}
		if got := h.depState(d.id); got != "ready" {
			t.Fatalf("%s: the deployment is %s", c.to, got)
		}
		if n := h.count(`SELECT count(*) FROM replicas WHERE deployment_id = $1`, d.id); n != 3 {
			t.Fatalf("%s: replicas = %d, want the same 3", c.to, n)
		}
	}
}

// A rolling step waits while a new replica is not healthy, and goes on when it is.
func TestARollingUpdateWaitsForTheHealthOfTheNewReplicas(t *testing.T) {
	t.Parallel()
	h := newHealth(t)
	d, kernels := h.deployWithCheck()
	h.set(session.KernelHealthy, kernels...)
	h.settle(true, func() bool { return h.depState(d.id) == "ready" })
	next := h.activate(d.id, 2, deployment.StrategyRolling, `{}`)
	h.checked(next)
	var made []string
	h.settle(true, func() bool { made = append(made, h.kernels(d.id)...); return len(made) > 0 })
	replicas := func() string {
		return h.text(`SELECT string_agg(id::text || state, ',' ORDER BY id) FROM replicas WHERE deployment_id = $1`, d.id)
	}
	// A healthy new replica turns unhealthy before the step after it.
	h.set(session.KernelHealthy, made...)
	h.set(session.KernelUnhealthy, made[0])
	for range 5 {
		h.round(true)
	}
	made = append(made, h.kernels(d.id)...)
	before := replicas()
	for range 5 {
		h.round(true)
	}
	if got := h.depState(d.id); got != "deploying" || replicas() != before {
		t.Fatalf("with a new replica not healthy the deployment is %s and its replicas went on", got)
	}
	h.settle(true, func() bool {
		made = append(made, h.kernels(d.id)...)
		h.set(session.KernelHealthy, made[len(made)-1])
		h.set(session.KernelHealthy, made[0])
		return h.depState(d.id) == "ready"
	})
	if got := h.text(`SELECT current_revision_id::text FROM replica_groups WHERE deployment_id = $1 AND state = 'ready'`, d.id); got != next.String() {
		t.Fatalf("revision after the update = %s, want %s", got, next)
	}
}

// During a canary the health of a replica pends the frontends, and an unhealthy target group
// stays ready.
func TestTheHealthOfACanaryReplicaPendsTheFrontends(t *testing.T) {
	t.Parallel()
	h := newHealth(t)
	settings := `{"step_weight": 25, "step_interval_seconds": 3600}`
	d := h.newDeployed(deployment.StrategyCanary, settings, 2)
	next := h.activate(d.id, 2, deployment.StrategyCanary, settings)
	h.checked(next)
	var made []string
	h.settle(true, func() bool {
		made = append(made, h.kernels(d.id)...)
		tg := h.targetGroup(d.id)
		if tg == uuid.Nil {
			return false
		}
		return h.count(`SELECT count(*) FROM replicas WHERE replica_group_id = $1 AND state = 'running'`, tg) == 2
	})
	frontend := h.frontend(d.id)
	tg := h.targetGroup(d.id)
	state := func() string { return h.text(`SELECT state FROM replica_groups WHERE id = $1`, tg) }
	h.applied(frontend)
	h.set(session.KernelHealthy, made...)
	h.wantFrontend(frontend, "pending", "after a replica is healthy")
	h.settle(true, func() bool { return state() == "ready" })
	h.applied(frontend)
	h.set(session.KernelUnhealthy, made...)
	h.wantFrontend(frontend, "pending", "after every target replica is unhealthy")
	for range 3 {
		h.round(true)
	}
	if got, dep := state(), h.depState(d.id); got != "ready" || dep != "deploying" {
		t.Fatalf("the target group is %s and the deployment %s", got, dep)
	}
}

// notified returns the types a new store wakes while record runs.
func (h *health) notified(record func(*workerdeployment.Store)) []string {
	h.t.Helper()
	wake, err := wakeup.New(h.pool, wakeup.Options{})
	if err != nil {
		h.t.Fatal(err)
	}
	store, err := workerdeployment.New(h.pool, wake, workerdeployment.Collaborators{Sessions: fakeSessions{}}, workerdeployment.Options{})
	if err != nil {
		h.t.Fatal(err)
	}
	conn, err := h.pool.Acquire(h.ctx)
	if err != nil {
		h.t.Fatal(err)
	}
	defer conn.Release()
	if _, err := conn.Exec(h.ctx, "LISTEN "+wakeup.Channel); err != nil {
		h.t.Fatal(err)
	}
	record(store)
	ctx, cancel := context.WithTimeout(h.ctx, 3*time.Second)
	defer cancel()
	g, _ := routine.NewGroup(ctx)
	g.Go(createRoutine{name: "wake", run: wake.Run})
	var types []string
	for {
		note, err := conn.Conn().WaitForNotification(ctx)
		if err != nil {
			break
		}
		types = append(types, note.Payload)
	}
	// The notifier ends with ctx.
	_ = g.Wait()
	slices.Sort(types)
	return types
}

func TestAChangeOfHealthWakesTheMachinesThatReadTheTraffic(t *testing.T) {
	t.Parallel()
	h := newHealth(t)
	d, _ := h.deployWithCheck()
	h.observe()
	id := entity.NewID[deployment.ReplicaKind](h.scan(`SELECT id FROM replicas WHERE deployment_id = $1 LIMIT 1`, d.id))
	record := func(to session.KernelHealth) []string {
		return h.notified(func(store *workerdeployment.Store) {
			reports := map[deployment.ReplicaID]session.KernelHealthReport{id: {Health: to, At: time.Now()}}
			if err := store.RecordHealth(h.ctx, []deployment.ReplicaID{id}, reports); err != nil {
				t.Fatal(err)
			}
		})
	}
	want := []string{"deployment", "deployment_group", "replica", "replica_group"}
	if got := record(session.KernelHealthy); !slices.Equal(got, want) {
		t.Errorf("a change wakes %v, want %v", got, want)
	}
	if got := record(session.KernelHealthy); len(got) != 0 {
		t.Errorf("an unchanged health wakes %v", got)
	}
}

// A replica is labelled receiving in the pass that finds it healthy, also with the skip of the
// loop: a new one has no label written before, and one labelled not_receiving just before is
// written again.
func TestAHealthyReplicaIsLabelledAtOnce(t *testing.T) {
	t.Parallel()
	h := newHealth(t)
	_, kernels := h.deployWithCheck()
	receives := func() bool {
		got, ok := h.env.AppAddress.Replica(kernels[0])
		return ok && got.Receiving
	}
	set := func(to session.KernelHealth) {
		t.Helper()
		if err := h.env.Kernel.SetHealth(kernels[0], to); err != nil {
			t.Fatal(err)
		}
		h.keeping()
	}
	h.keeping()
	if n := h.count(`SELECT count(*) FROM runtime_objects WHERE external_kind = 'traffic_label'`); n != 0 {
		t.Errorf("labels recorded of replicas that never took traffic = %d, want 0", n)
	}
	for _, to := range []session.KernelHealth{session.KernelHealthy, session.KernelUnhealthy, session.KernelHealthy} {
		set(to)
		if got := receives(); got != (to == session.KernelHealthy) {
			t.Fatalf("%s: the Pod receives %v", to, got)
		}
	}
}

// A replica whose recorded health and traffic disagree, as one made active before the health
// moved the traffic, follows the report.
func TestAnUnchangedHealthStillSetsTheTraffic(t *testing.T) {
	t.Parallel()
	h := newHealth(t)
	d, _ := h.deployWithCheck()
	h.observe()
	h.exec(`UPDATE replicas SET traffic = 'active' WHERE deployment_id = $1`, d.id)
	h.observe()
	if n := h.traffic(d.id); n != 0 {
		t.Fatalf("unhealthy replicas that serve = %d, want 0", n)
	}
}
