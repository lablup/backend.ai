package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/reconcile"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
	workerdeployment "github.com/lablup/backend.ai/internal/store/worker/deployment"
	deploymentmachine "github.com/lablup/backend.ai/internal/worker/machines/deployment"
	replicamachine "github.com/lablup/backend.ai/internal/worker/machines/replica"
	replicagroupmachine "github.com/lablup/backend.ai/internal/worker/machines/replicagroup"
)

// fakeSessions makes a pending session for each replica and ends a session at once. The test
// reports a session running by updating its row.
type fakeSessions struct{}

func (fakeSessions) Create(ctx context.Context, tx pgx.Tx, in deployment.ReplicaSession) (deployment.SessionResult, error) {
	var id uuid.UUID
	err := tx.QueryRow(ctx, `INSERT INTO sessions (name, session_type, tier, cluster_size, resource_group_id, project_id, state, agent_selection_policy, handler_options, desired_state, state_changed_at, updated_at, replica_id)
		VALUES (gen_random_uuid()::text, 'interactive', 0, 1, $1, $2, 'pending', 'strict', '{}', 'running', now(), now(), $3) RETURNING id`,
		in.ResourceGroupID.UUID(), in.ProjectID.UUID(), in.ReplicaID.UUID()).Scan(&id)
	if err != nil {
		return deployment.SessionResult{}, err
	}
	return deployment.SessionResult{SessionID: entity.NewID[entity.SessionKind](id)}, nil
}

func (fakeSessions) Terminate(ctx context.Context, tx pgx.Tx, ids []entity.SessionID, _ bool) error {
	list := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		list = append(list, id.UUID())
	}
	_, err := tx.Exec(ctx, `UPDATE sessions SET state = 'terminated', desired_state = 'terminated', terminated_at = now(), state_changed_at = now() WHERE id = ANY($1)`, list)
	return err
}

// harness runs the Steps and the Actions of the three Machines one pass at a time, as the
// loop of the worker does, and plays the sessions.
type harness struct {
	t      *testing.T
	pool   *pgxpool.Pool
	ctx    context.Context
	fix    *pgxpool.Conn
	steps  []func()
	domain uuid.UUID
	owner  uuid.UUID
	proj   uuid.UUID
	rg     uuid.UUID
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	pool := dbtest.New(t)
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())
	wake, err := wakeup.New(pool, wakeup.Options{})
	if err != nil {
		t.Fatal(err)
	}
	store, err := workerdeployment.New(pool, wake, workerdeployment.Collaborators{Sessions: fakeSessions{}})
	if err != nil {
		t.Fatal(err)
	}
	deployments, err := deploymentmachine.New(store)
	if err != nil {
		t.Fatal(err)
	}
	groups, err := replicagroupmachine.New(store)
	if err != nil {
		t.Fatal(err)
	}
	replicas, err := replicamachine.New(store)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(conn.Release)
	h := &harness{t: t, pool: pool, ctx: ctx, fix: conn}
	h.steps = []func(){
		func() { runMachine(h, deployments) },
		func() { runMachine(h, groups) },
		func() { runMachine(h, replicas) },
	}
	h.exec(`SET session_replication_role = replica`)
	h.domain = h.scan(`INSERT INTO domains (name, state) VALUES ($1, 'ready') RETURNING id`, "home-"+tail())
	h.owner = h.user()
	h.proj = h.project()
	profile := h.scan(`INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES ($1, 'fifo', '{}') RETURNING id`, "sp"+tail())
	h.rg = h.scan(`INSERT INTO resource_groups (name, scheduling_profile_id) VALUES ($1, $2) RETURNING id`, "rg"+tail(), profile)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []entity.RuntimeID{entity.NewID[entity.ProjectKind](h.proj).Runtime(), entity.NewID[entity.UserKind](h.owner).Runtime()} {
		if err := graph.New().ProvisionGlobal(ctx, tx, id); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	return h
}

func tail() string {
	s := uuid.Must(uuid.NewV7()).String()
	return s[len(s)-8:]
}

func (h *harness) exec(sql string, args ...any) {
	h.t.Helper()
	if _, err := h.fix.Exec(h.ctx, sql, args...); err != nil {
		h.t.Fatalf("%s: %v", sql, err)
	}
}

func (h *harness) scan(sql string, args ...any) uuid.UUID {
	h.t.Helper()
	var id uuid.UUID
	if err := h.fix.QueryRow(h.ctx, sql, args...).Scan(&id); err != nil {
		h.t.Fatalf("%s: %v", sql, err)
	}
	return id
}

func (h *harness) text(sql string, args ...any) string {
	h.t.Helper()
	var s string
	if err := h.pool.QueryRow(h.ctx, sql, args...).Scan(&s); err != nil {
		h.t.Fatalf("%s: %v", sql, err)
	}
	return s
}

func (h *harness) count(sql string, args ...any) int {
	h.t.Helper()
	var n int
	if err := h.pool.QueryRow(h.ctx, sql, args...).Scan(&n); err != nil {
		h.t.Fatalf("%s: %v", sql, err)
	}
	return n
}

func (h *harness) user() uuid.UUID {
	name := "u" + tail()
	h.exec(`INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ($1::text, 0, 0, 0, 0)`, name)
	return h.scan(`WITH rp AS (INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id),
		sp AS (INSERT INTO storage_policies (name) VALUES (gen_random_uuid()::text) RETURNING id)
		INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id, state, desired_state, deleted_at)
		SELECT $1::text, $1::text||'@example.com', $2, 'user', $1::text, false, rp.id, sp.id, 'ready', NULL, NULL FROM rp, sp
		RETURNING id`, name, h.domain)
}

func (h *harness) project() uuid.UUID {
	policy := "pp" + tail()
	h.exec(`INSERT INTO project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ($1, 0, 0, 0)`, policy)
	return h.scan(`INSERT INTO projects (name, total_resource_slots, allowed_vfolder_hosts, resource_policy, type, domain_id)
		VALUES ($1, '{}', '{}', $2, 'general', $3) RETURNING id`, "p"+tail(), policy, h.domain)
}

// revision makes a revision of the deployment with no grace period, so a replica ends at once.
func (h *harness) revision(dep uuid.UUID, number int) uuid.UUID {
	return h.scan(`INSERT INTO deployment_revisions (deployment_id, revision_number, runtime_variant_id, termination_grace_period)
		VALUES ($1, $2, gen_random_uuid(), 0) RETURNING id`, dep, number)
}

// deployed is a deployment with its primary replica group.
type deployed struct {
	id      uuid.UUID
	group   uuid.UUID
	current uuid.UUID
}

// newDeployed makes a ready deployment that serves n replicas of its first revision, or a
// pending one with no revision served when n is 0.
func (h *harness) newDeployed(strategy, settings string, n int) deployed {
	dep := uuid.Must(uuid.NewV7())
	sessionGroup := h.scan(`INSERT INTO session_groups (project_id, owner_user_id, placement_direction, placement_enforcement) VALUES ($1, $2, 'spread', 'preferred') RETURNING id`, h.proj, h.owner)
	state := "ready"
	if n == 0 {
		state = "pending"
	}
	h.exec(`INSERT INTO deployments (id, name, owner_id, project_id, domain_id, resource_group_id, open_to_public, state, desired_state, state_changed_at, updated_at, replica_count, strategy, strategy_settings)
		VALUES ($1, $2, $3, $4, $5, $6, false, $7, 'ready', now(), now(), $8, $9, $10::jsonb)`, dep, "d"+tail(), h.owner, h.proj, h.domain, h.rg, state, max(n, 3), strategy, settings)
	d := deployed{id: dep}
	d.current = h.revision(dep, 1)
	if n == 0 {
		h.exec(`UPDATE deployments SET target_revision_id = $2 WHERE id = $1`, dep, d.current)
		d.group = h.scan(`INSERT INTO replica_groups (deployment_id, session_group_id, state, state_changed_at) VALUES ($1, $2, 'ready', now()) RETURNING id`, dep, sessionGroup)
	} else {
		d.group = h.scan(`INSERT INTO replica_groups (deployment_id, current_revision_id, desired_current_replica_count, session_group_id, state, state_changed_at)
			VALUES ($1, $2, $3, $4, 'ready', now()) RETURNING id`, dep, d.current, n, sessionGroup)
		h.exec(`UPDATE deployments SET replica_count = $2 WHERE id = $1`, dep, n)
		for range n {
			h.serving(dep, d.group, d.current)
		}
	}
	h.exec(`UPDATE deployments SET primary_replica_group_id = $2 WHERE id = $1`, dep, d.group)
	if n > 0 {
		h.exec(`UPDATE deployments SET target_revision_id = $2 WHERE id = $1`, dep, d.current)
	}
	return d
}

// serving adds a running replica of the revision that serves traffic, with its running session.
func (h *harness) serving(dep, group, revision uuid.UUID) {
	replica := h.scan(`INSERT INTO replicas (deployment_id, replica_group_id, revision_id, state, state_changed_at, traffic) VALUES ($1, $2, $3, 'running', now(), 'active') RETURNING id`, dep, group, revision)
	h.exec(`INSERT INTO sessions (name, session_type, tier, cluster_size, resource_group_id, project_id, state, agent_selection_policy, handler_options, desired_state, state_changed_at, updated_at, replica_id)
		VALUES (gen_random_uuid()::text, 'interactive', 0, 1, $1, $2, 'running', 'strict', '{}', 'running', now(), now(), $3)`, h.rg, h.proj, replica)
}

// activate makes a new revision of the deployment the one it aims at.
func (h *harness) activate(dep uuid.UUID, number int, strategy, settings string) uuid.UUID {
	rev := h.revision(dep, number)
	h.exec(`UPDATE deployments SET target_revision_id = $2, strategy = $3, strategy_settings = $4::jsonb WHERE id = $1`, dep, rev, strategy, settings)
	return rev
}

// round runs every Step and Action of the three Machines once.
func (h *harness) round(run bool) {
	h.t.Helper()
	for _, step := range h.steps {
		step()
	}
	if run {
		h.exec(`UPDATE sessions SET state = 'running', state_changed_at = now() WHERE state = 'pending' AND replica_id IS NOT NULL`)
	}
}

// settle runs rounds until done holds, at most 60.
func (h *harness) settle(run bool, done func() bool) {
	h.t.Helper()
	for range 60 {
		h.round(run)
		if done() {
			return
		}
	}
	h.t.Fatal("the deployment did not settle in 60 rounds")
}

func (h *harness) depState(id uuid.UUID) string {
	return h.text(`SELECT state FROM deployments WHERE id = $1`, id)
}

func (h *harness) weight(group uuid.UUID) int {
	return h.count(`SELECT traffic_weight FROM replica_groups WHERE id = $1`, group)
}

func (h *harness) targetGroup(dep uuid.UUID) uuid.UUID {
	var id uuid.NullUUID
	if err := h.pool.QueryRow(h.ctx, `SELECT target_replica_group_id FROM deployments WHERE id = $1`, dep).Scan(&id); err != nil {
		h.t.Fatal(err)
	}
	return id.UUID
}

// actionMachine is a Machine with Actions.
type actionMachine[S, D ~string] interface {
	reconcile.Machine[S, D]
	Actions() []reconcile.Action[S, D]
}

// work is the candidates of one Step or Action and how to apply it.
type work[S, D ~string] struct {
	phase string
	ids   []entity.RuntimeID
	match func(row worker.Row[S, D]) bool
	apply func(ctx context.Context, rows []worker.Row[S, D]) ([]reconcile.Result, error)
}

// runMachine runs the Steps, then the Actions, of one Machine on their candidates.
func runMachine[S, D ~string](h *harness, m actionMachine[S, D]) {
	h.t.Helper()
	b := reconcile.Backoff{Base: time.Second, Max: time.Minute}
	for _, s := range m.Steps() {
		ids, err := s.Candidates(h.ctx, b, 100)
		if err != nil {
			h.t.Fatalf("candidates %s: %v", s.Transition().Phase, err)
		}
		tr := s.Transition()
		runWork(h, m, work[S, D]{
			phase: tr.Phase, ids: ids, apply: s.Apply,
			match: func(row worker.Row[S, D]) bool { return row.State == tr.From && row.Desired == tr.Desired },
		})
	}
	for _, a := range m.Actions() {
		ids, err := a.Candidates(h.ctx, b, nil, 100)
		if err != nil {
			h.t.Fatalf("candidates %s: %v", a.Phase(), err)
		}
		runWork(h, m, work[S, D]{
			phase: a.Phase(), ids: ids, apply: a.Apply,
			match: func(row worker.Row[S, D]) bool { return row.State == a.State() },
		})
	}
}

func runWork[S, D ~string](h *harness, m reconcile.Machine[S, D], w work[S, D]) {
	h.t.Helper()
	if len(w.ids) == 0 {
		return
	}
	current, err := m.Current(h.ctx, w.ids)
	if err != nil {
		h.t.Fatalf("current for %s: %v", w.phase, err)
	}
	var rows []worker.Row[S, D]
	for _, r := range current {
		if w.match(r) {
			rows = append(rows, r)
		}
	}
	if len(rows) == 0 {
		return
	}
	results, err := w.apply(h.ctx, rows)
	if err != nil {
		h.t.Fatalf("apply %s: %v", w.phase, err)
	}
	for _, r := range results {
		if r.Kind == reconcile.Retry {
			h.t.Fatalf("apply %s asked for a retry", w.phase)
		}
	}
}

func TestADeploymentOfThreeReplicasBecomesReadyAndServesThem(t *testing.T) {
	h := newHarness(t)
	d := h.newDeployed(deployment.StrategyRolling, `{}`, 0)
	h.settle(true, func() bool { return h.depState(d.id) == "ready" })
	if n := h.count(`SELECT count(*) FROM replicas WHERE deployment_id = $1 AND state = 'running' AND traffic = 'active'`, d.id); n != 3 {
		t.Fatalf("replicas that serve = %d, want 3", n)
	}
	if got := h.text(`SELECT g.current_revision_id::text FROM replica_groups g JOIN deployments d ON d.primary_replica_group_id = g.id WHERE d.id = $1`, d.id); got != d.current.String() {
		t.Fatalf("current revision of the primary group = %s, want %s", got, d.current)
	}
}

func TestAManualBlueGreenSwitchesWhenTheWeightIsSetTo100(t *testing.T) {
	h := newHarness(t)
	d := h.newDeployed(deployment.StrategyBlueGreen, `{}`, 2)
	next := h.activate(d.id, 2, deployment.StrategyBlueGreen, `{}`)
	h.settle(true, func() bool {
		tg := h.targetGroup(d.id)
		return tg != uuid.Nil && h.text(`SELECT state FROM replica_groups WHERE id = $1`, tg) == "ready"
	})
	tg := h.targetGroup(d.id)
	for range 5 {
		h.round(true)
	}
	if got := h.depState(d.id); got != "deploying" || h.weight(tg) != 0 || h.targetGroup(d.id) != tg {
		t.Fatalf("a manual blue_green moved the traffic by itself: state %s, weight %d", got, h.weight(tg))
	}
	h.exec(`UPDATE replica_groups SET traffic_weight = 100, traffic_weight_changed_at = now() WHERE id = $1`, tg)
	h.settle(true, func() bool { return h.depState(d.id) == "ready" })
	if got := h.text(`SELECT primary_replica_group_id::text FROM deployments WHERE id = $1`, d.id); got != tg.String() {
		t.Fatalf("primary group = %s, want the new group %s", got, tg)
	}
	if got := h.text(`SELECT state FROM replica_groups WHERE id = $1`, d.group); got != "terminated" {
		t.Fatalf("old group state = %s, want terminated", got)
	}
	if got := h.text(`SELECT current_revision_id::text FROM replica_groups WHERE id = $1`, tg); got != next.String() {
		t.Fatalf("current revision of the new group = %s, want %s", got, next)
	}
}

func TestACanaryRaisesTheWeightByTheStepAtEachInterval(t *testing.T) {
	h := newHarness(t)
	settings := `{"step_weight": 25, "step_interval_seconds": 3600}`
	d := h.newDeployed(deployment.StrategyCanary, settings, 2)
	h.activate(d.id, 2, deployment.StrategyCanary, settings)
	h.settle(true, func() bool {
		tg := h.targetGroup(d.id)
		return tg != uuid.Nil && h.text(`SELECT state FROM replica_groups WHERE id = $1`, tg) == "ready"
	})
	tg := h.targetGroup(d.id)
	h.round(true)
	if w := h.weight(tg); w != 0 {
		t.Fatalf("weight before the first interval = %d, want 0", w)
	}
	for _, want := range []int{25, 50, 75} {
		h.exec(`UPDATE replica_groups SET state_changed_at = now() - interval '2 hours', traffic_weight_changed_at = now() - interval '2 hours' WHERE id = $1`, tg)
		h.round(true)
		if w := h.weight(tg); w != want {
			t.Fatalf("weight after the interval = %d, want %d", w, want)
		}
		if w := h.weight(d.group); w != 100-want {
			t.Fatalf("weight of the primary group = %d, want %d", w, 100-want)
		}
		h.round(true)
		if w := h.weight(tg); w != want {
			t.Fatalf("weight changed within the interval: %d, want %d", w, want)
		}
	}
	h.exec(`UPDATE replica_groups SET state_changed_at = now() - interval '2 hours', traffic_weight_changed_at = now() - interval '2 hours' WHERE id = $1`, tg)
	h.settle(true, func() bool { return h.depState(d.id) == "ready" })
	if got := h.text(`SELECT primary_replica_group_id::text FROM deployments WHERE id = $1`, d.id); got != tg.String() {
		t.Fatalf("primary group = %s, want the canary group %s", got, tg)
	}
}

func TestADeploymentNotReadyInTimeRollsBackAndRecordsWhy(t *testing.T) {
	h := newHarness(t)
	d := h.newDeployed(deployment.StrategyRolling, `{}`, 2)
	h.exec(`UPDATE deployments SET deploying_timeout_seconds = 1 WHERE id = $1`, d.id)
	h.activate(d.id, 2, deployment.StrategyRolling, `{}`)
	h.settle(false, func() bool { return h.depState(d.id) == "deploying" })
	h.exec(`UPDATE deployments SET state_changed_at = now() - interval '1 hour' WHERE id = $1`, d.id)
	h.settle(false, func() bool { return h.depState(d.id) == "ready" })
	if got := h.text(`SELECT target_revision_id::text FROM deployments WHERE id = $1`, d.id); got != d.current.String() {
		t.Fatalf("target revision after the rollback = %s, want the previous %s", got, d.current)
	}
	if got := h.text(`SELECT result || ' ' || error_code FROM transition_history WHERE target_id = $1 AND to_state = 'rolling_back'`, d.id); got != "failure deploying_timeout" {
		t.Fatalf("history of the rollback = %q, want failure deploying_timeout", got)
	}
	if n := h.count(`SELECT count(*) FROM replicas WHERE deployment_id = $1 AND state <> 'terminated' AND revision_id <> $2`, d.id, d.current); n != 0 {
		t.Fatalf("%d replicas of the failed revision remain", n)
	}
}
