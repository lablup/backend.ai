package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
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
	m, err := replicamachine.New(h.store, environment.NewSessionRouter(reg), nil)
	if err != nil {
		t.Fatal(err)
	}
	return &health{harness: h, env: env, observe: func() { runMachine(h, m) }}
}

// deployWithCheck makes a deployment of three running replicas of a revision with a health
// check, and gives each the kernel that serves it, in the fake environment.
func (h *health) deployWithCheck() (deployed, []string) {
	h.t.Helper()
	d := h.newDeployed(deployment.StrategyRolling, `{}`, 0)
	h.exec(`UPDATE deployment_revisions SET health_check_port = 8000, health_check_path = '/health', health_check_interval = 1,
		health_check_max_retries = 3, health_check_initial_delay = 0, health_check_max_wait_time = 5,
		health_check_expected_status_code = 200 WHERE id = $1`, d.current)
	h.settle(true, func() bool { return h.depState(d.id) == "ready" })
	agent := h.scan(`INSERT INTO agents (name, resource_group_id, version, architecture) VALUES ('agent-'||gen_random_uuid()::text, $1, '1', 'x86_64') RETURNING id`, h.rg)
	var kernels []string
	for range 3 {
		kernel := h.scan(`WITH s AS (SELECT s.id FROM sessions s JOIN replicas r ON r.id = s.replica_id
				WHERE r.deployment_id = $1 AND NOT EXISTS (SELECT 1 FROM kernels k WHERE k.session_id = s.id) LIMIT 1),
			g AS (INSERT INTO kernel_groups (id, session_id, role, replica_count, image_name, architecture)
				SELECT gen_random_uuid(), s.id, 'main', 1, 'img', 'x86_64' FROM s RETURNING id, session_id)
			INSERT INTO kernels (id, session_id, kernel_group_id, cluster_idx, local_rank, cluster_hostname, agent_id, state, state_changed_at, updated_at)
			SELECT gen_random_uuid(), g.session_id, g.id, 1, 0, 'main1', $2, 'running', now(), now() FROM g RETURNING id`, d.id, agent)
		request := session.KernelRequest{Name: kernel.String(), HealthCheck: &session.HealthCheck{Port: 8000}}
		if _, err := h.env.Kernel.CreateKernel(h.ctx, request); err != nil {
			h.t.Fatal(err)
		}
		kernels = append(kernels, kernel.String())
	}
	return d, kernels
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
	h := newHealth(t)
	d, kernels := h.deployWithCheck()
	written := func() string {
		return h.text(`SELECT string_agg(o.observed_at::text, ',' ORDER BY o.id) FROM runtime_objects o
			JOIN replicas r ON r.id = o.target_id WHERE r.deployment_id = $1`, d.id)
	}
	set := func(to session.KernelHealth) {
		if err := h.env.Kernel.SetHealth(kernels[0], to); err != nil {
			t.Fatal(err)
		}
		h.observe()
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
	set(session.KernelHealthy)
	if n := h.states(d.id, "healthy"); n != 1 {
		t.Fatalf("healthy replicas after an answer = %d, want 1", n)
	}
	set(session.KernelUnhealthy)
	if n := h.states(d.id, "unhealthy"); n != 3 {
		t.Fatalf("unhealthy replicas after the failures = %d, want 3", n)
	}
	set(session.KernelHealthy)
	h.env.Kernel.Disappear(kernels[0])
	h.observe()
	if h.states(d.id, "healthy") != 1 {
		t.Error("a replica with no report lost its health state")
	}
	if n := h.count(`SELECT count(*) FROM replicas WHERE deployment_id = $1 AND state = 'running' AND traffic = 'active'`, d.id); n != 3 {
		t.Errorf("replicas that serve = %d, want 3: the health changes no state and no traffic", n)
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
