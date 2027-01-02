package app_test

import (
	"context"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
	workerdeployment "github.com/lablup/backend.ai/internal/store/worker/deployment"
	workerproject "github.com/lablup/backend.ai/internal/store/worker/project"
	workersession "github.com/lablup/backend.ai/internal/store/worker/session"
)

// storeProjectEnv is the project store with the deployment and session operations the worker
// gives it, and the rows the children of the projects of a test have in common.
type storeProjectEnv struct {
	pool  *pgxpool.Pool
	store *workerproject.Store
	// ctx is a context of the worker, the actor of its records.
	ctx                  context.Context
	domain, owner, group uuid.UUID
}

func newStoreProjectEnv(t *testing.T) storeProjectEnv {
	t.Helper()
	pool := migrationtest.New(t)
	deployments, err := workerdeployment.NewComponentDeployments()
	if err != nil {
		t.Fatal(err)
	}
	s, err := workerproject.New(workerproject.Deps{
		Pool: pool, Wake: storeNotifier(t, pool), Deployments: deployments, Sessions: workersession.NewReplicaSessions()}, workerproject.Options{})
	if err != nil {
		t.Fatal(err)
	}
	e := storeProjectEnv{pool: pool, store: s, ctx: requestctx.WithActor(t.Context(), requestctx.WorkerActor())}
	e.domain = e.scan(t, `INSERT INTO domains (name, state) VALUES ($1, 'ready') RETURNING id`, "home-"+tail())
	name := "u" + tail()
	e.exec(t, `INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ($1::text, 0, 0, 0, 0)`, name)
	e.owner = e.scan(t, `WITH rp AS (INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id),
		sp AS (INSERT INTO storage_policies (name) VALUES (gen_random_uuid()::text) RETURNING id)
		INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id, state)
		SELECT $1::text, $1::text||'@example.com', $2, 'user', $1::text, false, rp.id, sp.id, 'ready' FROM rp, sp
		RETURNING id`, name, e.domain)
	profile := e.scan(t, `INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES ($1, 'fifo', '{}') RETURNING id`, "sp"+tail())
	e.group = e.scan(t, `INSERT INTO resource_groups (name, scheduling_profile_id) VALUES ($1, $2) RETURNING id`, "rg"+tail(), profile)
	return e
}

func (e storeProjectEnv) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := e.pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func (e storeProjectEnv) scan(t *testing.T, sql string, args ...any) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := e.pool.QueryRow(t.Context(), sql, args...).Scan(&id); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return id
}

// project makes a ready project, or a purging one.
func (e storeProjectEnv) project(t *testing.T, purging bool) uuid.UUID {
	t.Helper()
	policy := "pp" + tail()
	e.exec(t, `INSERT INTO project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ($1, 0, 0, 0)`, policy)
	id := e.scan(t, `INSERT INTO projects (name, total_resource_slots, allowed_vfolder_hosts, resource_policy, type, domain_id)
		VALUES ($1, '{}', '{}', $2, 'general', $3) RETURNING id`, "p"+tail(), policy, e.domain)
	if purging {
		e.exec(t, `UPDATE projects SET state = 'purging', desired_state = 'purged', deleted_at = now() WHERE id = $1`, id)
	}
	return id
}

func (e storeProjectEnv) deployment(t *testing.T, project uuid.UUID) uuid.UUID {
	t.Helper()
	return e.scan(t, `INSERT INTO deployments (name, owner_id, project_id, domain_id, resource_group_id, state, state_changed_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, 'ready', now(), now()) RETURNING id`, "d"+tail(), e.owner, project, e.domain, e.group)
}

// groupOf makes a deployment group in state with the component deployment.
func (e storeProjectEnv) groupOf(t *testing.T, project, deployment uuid.UUID, state string) uuid.UUID {
	t.Helper()
	id := e.scan(t, `INSERT INTO deployment_groups (project_id, owner_id, name, state, terminated_at)
		VALUES ($1, $2, $3, $4::text, CASE WHEN $4::text = 'terminated' THEN now() END) RETURNING id`, project, e.owner, "g"+tail(), state)
	e.exec(t, `INSERT INTO deployment_group_components (deployment_group_id, name, kind, deployment_id, spec, state)
		VALUES ($1, 'a', 'deployment', $2, '{}', 'created')`, id, deployment)
	return id
}

func (e storeProjectEnv) session(t *testing.T, project uuid.UUID, replica *uuid.UUID) uuid.UUID {
	t.Helper()
	return e.scan(t, `INSERT INTO sessions (name, session_type, tier, cluster_size, resource_group_id, project_id, state, agent_selection_policy, handler_options, desired_state, state_changed_at, updated_at, replica_id)
		VALUES (gen_random_uuid()::text, 'interactive', 0, 1, $1, $2, 'running', 'strict', '{}', 'running', now(), now(), $3) RETURNING id`, e.group, project, replica)
}

// replica makes a replica of the deployment. Its group and revision are not read, so their
// foreign keys are off.
func (e storeProjectEnv) replica(t *testing.T, deployment uuid.UUID) *uuid.UUID {
	t.Helper()
	var id uuid.UUID
	err := dbtest.InTx(t, e.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		return tx.QueryRow(t.Context(), `INSERT INTO replicas (deployment_id, replica_group_id, revision_id, state, state_changed_at, traffic)
			VALUES ($1, gen_random_uuid(), gen_random_uuid(), 'running', now(), 'active') RETURNING id`, deployment).Scan(&id)
	})
	if err != nil {
		t.Fatal(err)
	}
	return &id
}

func (e storeProjectEnv) network(t *testing.T, project uuid.UUID) uuid.UUID {
	t.Helper()
	return e.scan(t, `INSERT INTO networks (name, driver, project_id, state, state_changed_at)
		VALUES ($1, 'bridge', $2, 'ready', now()) RETURNING id`, "n"+tail(), project)
}

func (e storeProjectEnv) vfolder(t *testing.T, project uuid.UUID, state string) uuid.UUID {
	t.Helper()
	return e.scan(t, `INSERT INTO vfolders (name, project_id, unmanaged_path, quota_scope_id, usage_mode, cloneable, default_mount_permission, state)
		VALUES ($1, $2, '/mnt/x', 'user:x', 'model', false, 'rw', $3) RETURNING id`, "v"+tail(), project, state)
}

// projectChildren are the children of one project: a deployment group with its component, a
// deployment of its own, a replica session of each of the two deployments, a session, a
// network, a model card with its vfolder, and a ready, a failed and a creating vfolder.
type projectChildren struct {
	group, component, deployment              uuid.UUID
	componentSession, replicaSession, session uuid.UUID
	network, card, carded                     uuid.UUID
	ready, failed, creating                   uuid.UUID
}

func (e storeProjectEnv) children(t *testing.T, project uuid.UUID) projectChildren {
	t.Helper()
	var c projectChildren
	c.component = e.deployment(t, project)
	c.group = e.groupOf(t, project, c.component, "ready")
	c.deployment = e.deployment(t, project)
	c.componentSession = e.session(t, project, e.replica(t, c.component))
	c.replicaSession = e.session(t, project, e.replica(t, c.deployment))
	c.session = e.session(t, project, nil)
	c.network = e.network(t, project)
	c.carded = e.vfolder(t, project, "ready")
	c.card = e.scan(t, `INSERT INTO model_cards (name, project_id, vfolder_id, access_level) VALUES ($1, $2, $3, 'internal') RETURNING id`, "m"+tail(), project, c.carded)
	e.exec(t, `INSERT INTO virtual_entities (entity_type, entity_id) VALUES ('model_card', $1)`, c.card)
	c.ready = e.vfolder(t, project, "ready")
	c.failed = e.vfolder(t, project, "failed")
	c.creating = e.vfolder(t, project, "creating")
	return c
}

func (e storeProjectEnv) lines(t *testing.T, sql string, args ...any) []string {
	t.Helper()
	rows, err := e.pool.Query(t.Context(), sql, args...)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// childRows reads what a request changes on the children of a project, one line a row.
func (e storeProjectEnv) childRows(t *testing.T, project uuid.UUID) []string {
	t.Helper()
	return e.lines(t, `SELECT line FROM (
			SELECT 'group ' || id || ' ' || desired_state AS line FROM deployment_groups WHERE project_id = $1
			UNION ALL SELECT 'deployment ' || id || ' ' || desired_state FROM deployments WHERE project_id = $1
			UNION ALL SELECT 'session ' || id || ' ' || desired_state FROM sessions WHERE project_id = $1
			UNION ALL SELECT 'network ' || id || ' ' || COALESCE(desired_state, '-') FROM networks WHERE project_id = $1
			UNION ALL SELECT 'card ' || id FROM model_cards WHERE project_id = $1
			UNION ALL SELECT 'node ' || v.entity_id FROM virtual_entities v JOIN model_cards m ON m.id = v.entity_id WHERE m.project_id = $1
			UNION ALL SELECT 'vfolder ' || id || ' ' || COALESCE(desired_state, '-') FROM vfolders WHERE project_id = $1
		) x ORDER BY line`, project)
}

// desired reads the desired_state of the row of id, whichever of the tables holds it.
func (e storeProjectEnv) desired(t *testing.T, id uuid.UUID) string {
	t.Helper()
	return e.lines(t, `SELECT COALESCE(desired_state, '') FROM (
			SELECT id, desired_state FROM deployment_groups
			UNION ALL SELECT id, desired_state FROM deployments
			UNION ALL SELECT id, desired_state FROM sessions
			UNION ALL SELECT id, desired_state FROM networks
			UNION ALL SELECT id, desired_state FROM vfolders
		) x WHERE id = $1`, id)[0]
}

// requests are the desired_state records, "from>to" by target ("-" for no request).
func (e storeProjectEnv) requests(t *testing.T) map[uuid.UUID]string {
	t.Helper()
	out := map[uuid.UUID]string{}
	for _, l := range e.lines(t, `SELECT target_id::text || ' ' || COALESCE(from_state, '-') || '>' || to_state
		FROM transition_history WHERE category = 'desired_state'`) {
		id := uuid.MustParse(l[:36])
		if _, ok := out[id]; ok {
			t.Fatalf("two desired_state records of %s", id)
		}
		out[id] = l[37:]
	}
	return out
}

func (e storeProjectEnv) candidates(t *testing.T) []entity.ProjectID {
	t.Helper()
	ids, err := e.store.RequestChildrenCandidates(e.ctx, time.Second, time.Hour, 10)
	if err != nil {
		t.Fatal(err)
	}
	return ids
}

func TestRequestChildrenChangesOnlyTheChildrenOfAPurgingProject(t *testing.T) {
	t.Parallel()
	e := newStoreProjectEnv(t)
	purging, ready, deleted := e.project(t, true), e.project(t, false), e.project(t, false)
	e.exec(t, `UPDATE projects SET state = 'deleted', deleted_at = now() WHERE id = $1`, deleted)
	c := e.children(t, purging)
	others := map[uuid.UUID][]string{}
	for _, p := range []uuid.UUID{ready, deleted} {
		e.children(t, p)
		others[p] = e.childRows(t, p)
	}
	ids := []entity.ProjectID{
		entity.NewID[entity.ProjectKind](purging), entity.NewID[entity.ProjectKind](ready), entity.NewID[entity.ProjectKind](deleted),
	}
	only := ids[:1]

	if got := e.candidates(t); !slices.Equal(got, only) {
		t.Fatalf("candidates = %v, want %v", got, only)
	}
	changed, err := e.store.RequestChildren(e.ctx, ids)
	if err != nil || !slices.Equal(changed, only) {
		t.Fatalf("changed = %v, %v, want %v", changed, err, only)
	}

	for _, w := range []struct {
		name string
		id   uuid.UUID
		want string
	}{
		{"group", c.group, "terminated"},
		{"deployment", c.deployment, "terminated"},
		{"component of the group", c.component, "ready"},
		{"session", c.session, "terminated"},
		{"replica session of the deployment", c.replicaSession, "running"},
		{"replica session of the component", c.componentSession, "running"},
		{"network", c.network, "purged"},
		{"vfolder of the model card", c.carded, "purged"},
		{"ready vfolder", c.ready, "purged"},
		{"failed vfolder", c.failed, "purged"},
		{"creating vfolder", c.creating, ""},
	} {
		if got := e.desired(t, w.id); got != w.want {
			t.Errorf("%s desired_state = %q, want %q", w.name, got, w.want)
		}
	}
	if left := e.lines(t, `SELECT id::text FROM model_cards WHERE id = $1
		UNION ALL SELECT entity_id::text FROM virtual_entities WHERE entity_type = 'model_card' AND entity_id = $1`, c.card); len(left) != 0 {
		t.Errorf("model card rows and nodes left: %v", left)
	}
	for p, before := range others {
		if got := e.childRows(t, p); !slices.Equal(got, before) {
			t.Errorf("the children of %s changed: %v, want %v", p, got, before)
		}
	}
	want := map[uuid.UUID]string{
		c.group:      "ready>terminated",
		c.deployment: "ready>terminated",
		c.session:    "running>terminated",
		c.network:    "->purged",
		c.carded:     "->purged",
		c.ready:      "->purged",
		c.failed:     "->purged",
	}
	if got := e.requests(t); !maps.Equal(got, want) {
		t.Errorf("desired_state records = %v, want %v", got, want)
	}

	changed, err = e.store.RequestChildren(e.ctx, ids)
	if err != nil || len(changed) != 0 {
		t.Fatalf("a second request changed %v, %v", changed, err)
	}
	if got := e.requests(t); !maps.Equal(got, want) {
		t.Fatalf("desired_state records after a second request = %v, want %v", got, want)
	}
	if got := e.candidates(t); len(got) != 0 {
		t.Fatalf("candidates = %v, want none", got)
	}

	// A vfolder is asked once its creation ended.
	e.exec(t, `UPDATE vfolders SET state = 'failed' WHERE id = $1`, c.creating)
	if got := e.candidates(t); !slices.Equal(got, only) {
		t.Fatalf("candidates = %v, want %v", got, only)
	}
	if changed, err = e.store.RequestChildren(e.ctx, only); err != nil || !slices.Equal(changed, only) {
		t.Fatalf("changed = %v, %v, want %v", changed, err, only)
	}
	if got := e.desired(t, c.creating); got != "purged" {
		t.Fatalf("desired_state of the created vfolder = %q, want purged", got)
	}
}

func TestRequestChildrenEndsWhatAnEndedGroupOrDeploymentLeft(t *testing.T) {
	t.Parallel()
	e := newStoreProjectEnv(t)
	project := e.project(t, true)
	component := e.deployment(t, project)
	e.groupOf(t, project, component, "terminated")
	ended := e.deployment(t, project)
	session := e.session(t, project, e.replica(t, ended))
	e.exec(t, `UPDATE deployments SET state = 'terminated', terminated_at = now() WHERE id = $1`, ended)

	id := entity.NewID[entity.ProjectKind](project)
	if changed, err := e.store.RequestChildren(e.ctx, []entity.ProjectID{id}); err != nil || len(changed) != 1 {
		t.Fatalf("changed = %v, %v", changed, err)
	}
	want := map[uuid.UUID]string{component: "ready>terminated", session: "running>terminated"}
	if got := e.requests(t); !maps.Equal(got, want) {
		t.Fatalf("desired_state records = %v, want %v", got, want)
	}
}

func TestRequestChildrenWakesTheMachinesOfTheChangedTypes(t *testing.T) {
	t.Parallel()
	e := newStoreProjectEnv(t)
	project := e.project(t, true)
	e.session(t, project, nil)
	e.network(t, project)
	ctx, cancel := context.WithTimeout(e.ctx, time.Minute)
	defer cancel()
	conn, err := e.pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, `LISTEN `+wakeup.Channel); err != nil {
		t.Fatal(err)
	}
	id := entity.NewID[entity.ProjectKind](project)
	if changed, err := e.store.RequestChildren(ctx, []entity.ProjectID{id}); err != nil || len(changed) != 1 {
		t.Fatalf("changed = %v, %v", changed, err)
	}
	got := map[string]bool{}
	for range 2 {
		n, err := conn.Conn().WaitForNotification(ctx)
		if err != nil {
			t.Fatal(err)
		}
		got[n.Payload] = true
	}
	if !got["session"] || !got["network"] {
		t.Fatalf("payloads = %v, want session and network", got)
	}
	// Nothing else arrives; the notifier sends every 10ms.
	quiet, stop := context.WithTimeout(ctx, time.Second)
	defer stop()
	if n, err := conn.Conn().WaitForNotification(quiet); err == nil {
		t.Fatalf("another payload %q", n.Payload)
	}
}
