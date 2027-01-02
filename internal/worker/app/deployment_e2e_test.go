package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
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

// rejectSessions refuses every session creation, as the rules of the session creation do for a
// request over a quota.
type rejectSessions struct{ fakeSessions }

func (rejectSessions) Create(context.Context, pgx.Tx, deployment.ReplicaSession) (deployment.SessionResult, error) {
	return deployment.SessionResult{Rejected: "the project is over its session quota", Code: "quota_exceeded"}, nil
}

// deviceSessions keeps the device model each replica asks for.
type deviceSessions struct {
	fakeSessions
	asked *[]uuid.UUID
}

func (s deviceSessions) Create(ctx context.Context, tx pgx.Tx, in deployment.ReplicaSession) (deployment.SessionResult, error) {
	if in.DeviceModelID != nil {
		*s.asked = append(*s.asked, in.DeviceModelID.UUID())
	}
	return s.fakeSessions.Create(ctx, tx, in)
}

func TestReplicaSessionsTakeTheDeviceModelOfTheRevision(t *testing.T) {
	t.Parallel()
	var asked []uuid.UUID
	h := newHarnessWith(t, deviceSessions{asked: &asked})
	d := h.newDeployed("rolling", "{}", 0)
	model := h.scan(`INSERT INTO device_models (display_name, memory) VALUES ('H100', 80) RETURNING id`)
	h.exec(`UPDATE deployment_revisions SET device_model_id = $2 WHERE id = $1`, d.current, model)

	h.settle(true, func() bool { return len(asked) > 0 })
	if asked[0] != model {
		t.Errorf("device model of the replica = %s, want %s", asked[0], model)
	}
}

// harness runs the Steps and the Actions of the three Machines one pass at a time, as the
// loop of the worker does, and plays the sessions.
type harness struct {
	t     *testing.T
	pool  *pgxpool.Pool
	ctx   context.Context
	fix   *pgxpool.Conn
	store *workerdeployment.Store
	// wake is the wake-up notifier of store. Nothing runs it unless a test does.
	wake  *wakeup.Notifier
	steps []func()
	// retry lets an Action ask for a retry: the test makes a session creation fail.
	retry  bool
	domain uuid.UUID
	owner  uuid.UUID
	proj   uuid.UUID
	rg     uuid.UUID
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	return newHarnessWith(t, fakeSessions{})
}

func newHarnessWith(t *testing.T, sessions workerdeployment.Sessions) *harness {
	t.Helper()
	return newHarnessCollab(t, workerdeployment.Collaborators{Sessions: sessions})
}

// harnessOn is a harness on a database that holds its rows already.
func harnessOn(t *testing.T, pool *pgxpool.Pool, collab workerdeployment.Collaborators) *harness {
	t.Helper()
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())
	wake, err := wakeup.New(pool, wakeup.Options{})
	if err != nil {
		t.Fatal(err)
	}
	store, err := workerdeployment.New(pool, wake, collab, workerdeployment.Options{})
	if err != nil {
		t.Fatal(err)
	}
	deployments, err := deploymentmachine.New(store, deploymentmachine.Options{})
	if err != nil {
		t.Fatal(err)
	}
	groups, err := replicagroupmachine.New(store)
	if err != nil {
		t.Fatal(err)
	}
	replicas, err := replicamachine.New(store, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(conn.Release)
	h := &harness{t: t, pool: pool, ctx: ctx, fix: conn, store: store, wake: wake}
	h.steps = []func(){
		func() { runMachine(h, deployments) },
		func() { runMachine(h, groups) },
		func() { runMachine(h, replicas) },
	}
	return h
}

func newHarnessCollab(t *testing.T, collab workerdeployment.Collaborators) *harness {
	t.Helper()
	h := harnessOn(t, migrationtest.New(t), collab)
	h.exec(`SET session_replication_role = replica`)
	h.domain = h.scan(`INSERT INTO domains (name, state) VALUES ($1, 'ready') RETURNING id`, "home-"+tail())
	h.owner = h.user()
	h.proj = h.project()
	profile := h.scan(`INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES ($1, 'fifo', '{}') RETURNING id`, "sp"+tail())
	h.rg = h.scan(`INSERT INTO resource_groups (name, scheduling_profile_id) VALUES ($1, $2) RETURNING id`, "rg"+tail(), profile)
	tx, err := h.pool.Begin(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []entity.RuntimeID{entity.NewID[entity.ProjectKind](h.proj).Runtime(), entity.NewID[entity.UserKind](h.owner).Runtime()} {
		if err := graph.New().ProvisionGlobal(h.ctx, tx, id); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(h.ctx); err != nil {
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

// revision makes a complete revision of the deployment with no grace period, so a replica ends at once.
func (h *harness) revision(dep uuid.UUID, number int) uuid.UUID {
	return h.scan(`INSERT INTO deployment_revisions (deployment_id, revision_number, termination_grace_period, content_complete)
		VALUES ($1, $2, 0, true) RETURNING id`, dep, number)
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
	h.exec(`INSERT INTO deployments (id, name, owner_id, project_id, domain_id, resource_group_id, state, desired_state, state_changed_at, updated_at, replica_count, strategy, strategy_settings)
		VALUES ($1, $2, $3, $4, $5, $6, $7, 'ready', now(), now(), $8, $9, $10::jsonb)`, dep, "d"+tail(), h.owner, h.proj, h.domain, h.rg, state, max(n, 3), strategy, settings)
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
	runKeeping(h, m, nil)
}

// runKeeping is runMachine that keeps, in asked, the targets the label Actions returned Done or
// Applied for and gives them as skip, as the loop does within the poll interval.
func runKeeping[S, D ~string](h *harness, m actionMachine[S, D], asked map[string][]entity.RuntimeID) {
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
		keeps := asked != nil && a.Phase() == deployment.PhaseLabelTraffic
		var skip []entity.RuntimeID
		if keeps {
			skip = asked[string(a.State())]
		}
		ids, err := a.Candidates(h.ctx, b, skip, 100)
		if err != nil {
			h.t.Fatalf("candidates %s: %v", a.Phase(), err)
		}
		apply := a.Apply
		if keeps {
			apply = func(ctx context.Context, rows []worker.Row[S, D]) ([]reconcile.Result, error) {
				results, err := a.Apply(ctx, rows)
				for i, r := range results {
					if r.Kind == reconcile.Done || r.Kind == reconcile.Applied {
						asked[string(a.State())] = append(asked[string(a.State())], rows[i].ID)
					}
				}
				return results, err
			}
		}
		runWork(h, m, work[S, D]{
			phase: a.Phase(), ids: ids, apply: apply,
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
		if r.Kind == reconcile.Retry && !h.retry {
			h.t.Fatalf("apply %s asked for a retry", w.phase)
		}
	}
}

func TestADeploymentOfThreeReplicasBecomesReadyAndServesThem(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	d := h.newDeployed(deployment.StrategyRolling, `{}`, 0)
	h.settle(true, func() bool { return h.depState(d.id) == "ready" })
	if n := h.count(`SELECT count(*) FROM replicas WHERE deployment_id = $1 AND state = 'running' AND traffic = 'active'`, d.id); n != 3 {
		t.Fatalf("replicas that serve = %d, want 3", n)
	}
	if got := h.text(`SELECT g.current_revision_id::text FROM replica_groups g JOIN deployments d ON d.primary_replica_group_id = g.id WHERE d.id = $1`, d.id); got != d.current.String() {
		t.Fatalf("current revision of the primary group = %s, want %s", got, d.current)
	}
	if n := h.count(`SELECT count(*) FROM runtime_objects o JOIN replicas r ON r.id = o.target_id
		WHERE r.deployment_id = $1 AND o.target_type = 'replica' AND o.external_kind = 'health_check' AND o.external_id = r.id::text`, d.id); n != 3 {
		t.Fatalf("health check objects of the replicas = %d, want 3", n)
	}
}

func TestAManualBlueGreenSwitchesWhenTheWeightIsSetTo100(t *testing.T) {
	t.Parallel()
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

// age moves the state of the replica group, the write of its ratio and the time a ratio of its
// deployment was recorded applied two hours to the past.
func (h *harness) age(group uuid.UUID) {
	h.exec(`UPDATE replica_groups SET state_changed_at = now() - interval '2 hours', traffic_weight_changed_at = now() - interval '2 hours' WHERE id = $1`, group)
	h.exec(`UPDATE deployments SET traffic_applied_at = now() - interval '2 hours'
		WHERE id = (SELECT deployment_id FROM replica_groups WHERE id = $1) AND traffic_applied_at IS NOT NULL`, group)
}

func TestACanaryRaisesTheWeightByTheStepAtEachInterval(t *testing.T) {
	t.Parallel()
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
		h.age(tg)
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
	h.age(tg)
	h.settle(true, func() bool { return h.depState(d.id) == "ready" })
	if got := h.text(`SELECT primary_replica_group_id::text FROM deployments WHERE id = $1`, d.id); got != tg.String() {
		t.Fatalf("primary group = %s, want the canary group %s", got, tg)
	}
}

func TestADeploymentNotReadyInTimeRollsBackAndRecordsWhy(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	d := h.newDeployed(deployment.StrategyRolling, `{}`, 2)
	h.exec(`UPDATE deployments SET deploying_timeout_seconds = 1800 WHERE id = $1`, d.id)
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

func TestABlueGreenOrCanaryNotReadyInTimeRollsBackToThePrimaryGroup(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ strategy, settings string }{
		{deployment.StrategyBlueGreen, `{}`},
		{deployment.StrategyCanary, `{"step_weight": 25, "step_interval_seconds": 3600}`},
	} {
		t.Run(c.strategy, func(t *testing.T) {
			h := newHarness(t)
			d := h.newDeployed(c.strategy, c.settings, 2)
			h.exec(`UPDATE deployments SET deploying_timeout_seconds = 1800 WHERE id = $1`, d.id)
			h.activate(d.id, 2, c.strategy, c.settings)
			h.settle(false, func() bool { return h.depState(d.id) == "deploying" && h.targetGroup(d.id) != uuid.Nil })
			tg := h.targetGroup(d.id)
			h.exec(`UPDATE deployments SET state_changed_at = now() - interval '1 hour' WHERE id = $1`, d.id)
			h.settle(false, func() bool { return h.depState(d.id) == "ready" })
			if got := h.text(`SELECT target_revision_id::text FROM deployments WHERE id = $1`, d.id); got != d.current.String() {
				t.Fatalf("target revision after the rollback = %s, want the previous %s", got, d.current)
			}
			if got := h.text(`SELECT primary_replica_group_id::text FROM deployments WHERE id = $1`, d.id); got != d.group.String() {
				t.Fatalf("primary group = %s, want the old group %s", got, d.group)
			}
			if w := h.weight(d.group); w != 100 {
				t.Fatalf("weight of the primary group = %d, want 100", w)
			}
			if got := h.text(`SELECT state FROM replica_groups WHERE id = $1`, tg); got != "terminated" {
				t.Fatalf("state of the target group = %s, want terminated", got)
			}
			if got := h.text(`SELECT result || ' ' || error_code FROM transition_history WHERE target_id = $1 AND to_state = 'rolling_back'`, d.id); got != "failure deploying_timeout" {
				t.Fatalf("history of the rollback = %q, want failure deploying_timeout", got)
			}
		})
	}
}

func TestANewTargetGivesTheTrafficBackToThePrimaryGroup(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	settings := `{"step_weight": 25, "step_interval_seconds": 3600}`
	d := h.newDeployed(deployment.StrategyCanary, settings, 2)
	h.activate(d.id, 2, deployment.StrategyCanary, settings)
	h.settle(true, func() bool {
		tg := h.targetGroup(d.id)
		return tg != uuid.Nil && h.text(`SELECT state FROM replica_groups WHERE id = $1`, tg) == "ready"
	})
	old := h.targetGroup(d.id)
	h.age(old)
	h.round(true)
	if w := h.weight(d.group); w != 75 {
		t.Fatalf("weight of the primary group = %d, want 75", w)
	}
	h.activate(d.id, 3, deployment.StrategyCanary, settings)
	h.round(false)
	if got := h.targetGroup(d.id); got == uuid.Nil || got == old {
		t.Fatalf("target group = %s, want a new group other than %s", got, old)
	}
	if w := h.weight(d.group); w != 100 {
		t.Fatalf("weight of the primary group after a new target = %d, want 100", w)
	}
}

func TestReactivatingTheCurrentRevisionWhileDeployingFillsTheCurrentSide(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	d := h.newDeployed(deployment.StrategyRolling, `{}`, 2)
	next := h.activate(d.id, 2, deployment.StrategyRolling, `{}`)
	h.settle(false, func() bool {
		return h.count(`SELECT count(*) FROM replicas WHERE revision_id = $1 AND state = 'creating'`, next) > 0
	})
	h.exec(`UPDATE replicas SET state = 'terminated', traffic = 'inactive' WHERE id = (SELECT id FROM replicas WHERE revision_id = $1 AND state = 'running' LIMIT 1)`, d.current)
	h.exec(`UPDATE deployments SET target_revision_id = $2 WHERE id = $1`, d.id, d.current)
	h.settle(true, func() bool { return h.depState(d.id) == "ready" })
	if n := h.count(`SELECT count(*) FROM replicas WHERE deployment_id = $1 AND state = 'running' AND traffic = 'active' AND revision_id = $2`, d.id, d.current); n != 2 {
		t.Fatalf("replicas of the current revision that serve = %d, want 2", n)
	}
	if n := h.count(`SELECT count(*) FROM replicas WHERE deployment_id = $1 AND state <> 'terminated' AND revision_id = $2`, d.id, next); n != 0 {
		t.Fatalf("%d replicas of the abandoned revision remain", n)
	}
}

func TestAFailedReplicaBacksOffTheScalingOfItsGroupUntilAReplicaRuns(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	d := h.newDeployed(deployment.StrategyRolling, `{}`, 0)
	h.settle(false, func() bool {
		return h.count(`SELECT count(*) FROM replicas WHERE deployment_id = $1 AND state = 'creating'`, d.id) == 3
	})
	group := h.scan(`SELECT primary_replica_group_id FROM deployments WHERE id = $1`, d.id)
	replica := h.scan(`SELECT id FROM replicas WHERE deployment_id = $1 ORDER BY id LIMIT 1`, d.id)
	h.exec(`UPDATE sessions SET state = 'cancelled', desired_state = 'terminated', terminated_at = now(), state_changed_at = now() WHERE replica_id = $1`, replica)
	h.steps[2]()
	if got := h.text(`SELECT state FROM replicas WHERE id = $1`, replica); got != "terminated" {
		t.Fatalf("state of the replica whose session ended = %s, want terminated", got)
	}
	const failures = `SELECT count(*) FROM transition_history WHERE target_id = $1 AND target_type = 'replica_group' AND phase = 'scale' AND result = 'failure' AND error_code = 'session_start_failed'`
	if n := h.count(failures, group); n != 1 {
		t.Fatalf("scale failure rows of the group = %d, want 1", n)
	}
	in := func(b deployment.Backoff) bool {
		ids, err := h.store.ScaleCandidates(h.ctx, deployment.GroupDeploying, deployment.Scan[deployment.ReplicaGroupKind]{Backoff: b, Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range ids {
			if id.UUID() == group {
				return true
			}
		}
		return false
	}
	if in(deployment.Backoff{Base: time.Hour, Max: time.Hour}) {
		t.Fatal("the group is a candidate of the scaling within the backoff of its failure")
	}
	if !in(deployment.Backoff{}) {
		t.Fatal("the group is not a candidate of the scaling with no backoff, but it lacks a replica")
	}
	h.round(true)
	h.round(true)
	const completions = `SELECT count(*) FROM transition_history WHERE target_id = $1 AND target_type = 'replica_group' AND phase = 'scale' AND from_state = to_state AND result = 'success'`
	if n := h.count(completions, group); n != 1 {
		t.Fatalf("scale completion rows of the group once a replica ran = %d, want 1", n)
	}
	h.settle(true, func() bool { return h.depState(d.id) == "ready" })
}

func TestARejectedSessionCreationEndsItsReplicaWithTheResultFailure(t *testing.T) {
	t.Parallel()
	h := newHarnessWith(t, rejectSessions{})
	h.retry = true
	d := h.newDeployed(deployment.StrategyRolling, `{}`, 0)
	h.settle(false, func() bool {
		return h.count(`SELECT count(*) FROM replicas WHERE deployment_id = $1 AND state = 'terminated'`, d.id) > 0
	})
	if n := h.count(`SELECT count(*) FROM replicas WHERE deployment_id = $1 AND state <> 'terminated'`, d.id); n != 0 {
		t.Fatalf("%d replicas of a refused creation are not terminated", n)
	}
	if n := h.count(`SELECT count(*) FROM replicas WHERE deployment_id = $1 AND state = 'terminated'`, d.id); n == 0 {
		t.Fatal("no replica was made for the refused creation")
	}
	if n := h.count(`SELECT count(*) FROM sessions WHERE replica_id IN (SELECT id FROM replicas WHERE deployment_id = $1)`, d.id); n != 0 {
		t.Fatalf("%d sessions exist for a refused creation", n)
	}
	ended := `SELECT count(*) FROM transition_history h JOIN replicas r ON r.id = h.target_id
		WHERE r.deployment_id = $1 AND h.target_type = 'replica' AND h.from_state = 'creating' AND h.to_state = 'terminated'
			AND h.result = 'failure' AND h.error_code = 'quota_exceeded'`
	if n := h.count(ended, d.id); n == 0 {
		t.Fatal("the history has no failed move of the replica from creating to terminated")
	}
	group := h.scan(`SELECT primary_replica_group_id FROM deployments WHERE id = $1`, d.id)
	if n := h.count(`SELECT count(*) FROM transition_history WHERE target_id = $1 AND phase = 'scale' AND result = 'failure' AND error_code = 'quota_exceeded'`, group); n == 0 {
		t.Fatal("the group has no scale failure row")
	}
}

func TestAForcedTerminationEndsTheGroupsReplicasAndSessionsAtOnce(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	d := h.newDeployed(deployment.StrategyRolling, `{}`, 2)
	next := h.activate(d.id, 2, deployment.StrategyRolling, `{}`)
	h.settle(false, func() bool {
		return h.count(`SELECT count(*) FROM replicas WHERE revision_id = $1 AND state = 'creating'`, next) > 0
	})
	h.exec(`UPDATE deployments SET desired_state = 'terminated', force_requested_at = now() WHERE id = $1`, d.id)
	h.settle(false, func() bool { return h.depState(d.id) == "terminated" })
	if n := h.count(`SELECT count(*) FROM replica_groups WHERE deployment_id = $1 AND state <> 'terminated'`, d.id); n != 0 {
		t.Fatalf("%d replica groups remain", n)
	}
	if n := h.count(`SELECT count(*) FROM replicas WHERE deployment_id = $1 AND state <> 'terminated'`, d.id); n != 0 {
		t.Fatalf("%d replicas remain", n)
	}
	if n := h.count(`SELECT count(*) FROM sessions s JOIN replicas r ON r.id = s.replica_id WHERE r.deployment_id = $1 AND s.state NOT IN ('terminated', 'cancelled')`, d.id); n != 0 {
		t.Fatalf("%d sessions of the replicas are not ended", n)
	}
}

func TestABlueGreenGoingBackToTheCurrentRevisionDropsTheTargetGroupOnly(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	d := h.newDeployed(deployment.StrategyBlueGreen, `{}`, 2)
	h.activate(d.id, 2, deployment.StrategyBlueGreen, `{}`)
	h.settle(false, func() bool { return h.depState(d.id) == "deploying" && h.targetGroup(d.id) != uuid.Nil })
	old := h.targetGroup(d.id)
	h.exec(`UPDATE deployments SET target_revision_id = $2 WHERE id = $1`, d.id, d.current)
	h.settle(true, func() bool { return h.depState(d.id) == "ready" })
	if got := h.targetGroup(d.id); got != uuid.Nil {
		t.Fatalf("target group = %s, want none", got)
	}
	if got := h.text(`SELECT primary_replica_group_id::text FROM deployments WHERE id = $1`, d.id); got != d.group.String() {
		t.Fatalf("primary group = %s, want the old group %s", got, d.group)
	}
	if w := h.weight(d.group); w != 100 {
		t.Fatalf("weight of the primary group = %d, want 100", w)
	}
	if got := h.text(`SELECT state FROM replica_groups WHERE id = $1`, old); got != "terminated" {
		t.Fatalf("state of the dropped target group = %s, want terminated", got)
	}
	if n := h.count(`SELECT count(*) FROM replica_groups WHERE deployment_id = $1`, d.id); n != 2 {
		t.Fatalf("replica groups = %d, want 2: no group for the revision it went back to", n)
	}
}
