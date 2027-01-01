package workerproject_test

import (
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
)

// shared are the rows the children of the projects of a test have in common.
type shared struct {
	pool                 *pgxpool.Pool
	domain, owner, group uuid.UUID
}

func newShared(t *testing.T, pool *pgxpool.Pool) shared {
	t.Helper()
	domain := newDomain(t, pool)
	profile := scan(t, pool, `INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES ($1, 'fifo', '{}') RETURNING id`, "sp"+tail())
	group := scan(t, pool, `INSERT INTO resource_groups (name, scheduling_profile_id) VALUES ($1, $2) RETURNING id`, "rg"+tail(), profile)
	return shared{pool: pool, domain: domain, owner: newUser(t, pool, domain), group: group}
}

// children are the children of one project: a deployment group with its component, a
// deployment of its own, a replica session of each of the two deployments, a session, a
// network, a model card with its vfolder, and a ready, a failed and a creating vfolder.
type children struct {
	group, component, deployment              uuid.UUID
	componentSession, replicaSession, session uuid.UUID
	network, card, carded                     uuid.UUID
	ready, failed, creating                   uuid.UUID
}

func (s shared) deployment(t *testing.T, project uuid.UUID) uuid.UUID {
	t.Helper()
	return scan(t, s.pool, `INSERT INTO deployments (name, owner_id, project_id, domain_id, resource_group_id, state, state_changed_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, 'ready', now(), now()) RETURNING id`, "d"+tail(), s.owner, project, s.domain, s.group)
}

func (s shared) session(t *testing.T, project uuid.UUID, replica *uuid.UUID) uuid.UUID {
	t.Helper()
	return scan(t, s.pool, `INSERT INTO sessions (name, session_type, tier, cluster_size, resource_group_id, project_id, state, agent_selection_policy, handler_options, desired_state, state_changed_at, updated_at, replica_id)
		VALUES (gen_random_uuid()::text, 'interactive', 0, 1, $1, $2, 'running', 'strict', '{}', 'running', now(), now(), $3) RETURNING id`, s.group, project, replica)
}

// replica makes a replica of the deployment. Its group and revision are not read, so their
// foreign keys are off.
func (s shared) replica(t *testing.T, deployment uuid.UUID) *uuid.UUID {
	t.Helper()
	var id uuid.UUID
	err := dbtest.InTx(t, s.pool, func(tx pgx.Tx) error {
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

func (s shared) vfolder(t *testing.T, project uuid.UUID, state string) uuid.UUID {
	t.Helper()
	return scan(t, s.pool, `INSERT INTO vfolders (name, project_id, unmanaged_path, quota_scope_id, usage_mode, cloneable, default_mount_permission, state)
		VALUES ($1, $2, '/mnt/x', 'user:x', 'model', false, 'rw', $3) RETURNING id`, "v"+tail(), project, state)
}

func (s shared) children(t *testing.T, project uuid.UUID) children {
	t.Helper()
	var c children
	c.group = scan(t, s.pool, `INSERT INTO deployment_groups (project_id, owner_id, name, state) VALUES ($1, $2, $3, 'ready') RETURNING id`, project, s.owner, "g"+tail())
	c.component = s.deployment(t, project)
	exec(t, s.pool, `INSERT INTO deployment_group_components (deployment_group_id, name, kind, deployment_id, spec, state)
		VALUES ($1, 'a', 'deployment', $2, '{}', 'created')`, c.group, c.component)
	c.deployment = s.deployment(t, project)
	c.componentSession = s.session(t, project, s.replica(t, c.component))
	c.replicaSession = s.session(t, project, s.replica(t, c.deployment))
	c.session = s.session(t, project, nil)
	c.network = scan(t, s.pool, `INSERT INTO networks (name, driver, project_id, state, state_changed_at)
		VALUES ($1, 'bridge', $2, 'ready', now()) RETURNING id`, "n"+tail(), project)
	c.carded = s.vfolder(t, project, "ready")
	c.card = scan(t, s.pool, `INSERT INTO model_cards (name, project_id, vfolder_id, access_level) VALUES ($1, $2, $3, 'internal') RETURNING id`, "m"+tail(), project, c.carded)
	exec(t, s.pool, `INSERT INTO virtual_entities (entity_type, entity_id) VALUES ('model_card', $1)`, c.card)
	c.ready = s.vfolder(t, project, "ready")
	c.failed = s.vfolder(t, project, "failed")
	c.creating = s.vfolder(t, project, "creating")
	return c
}

// requests reads what a request changes on the children of a project, one line a row.
func requests(t *testing.T, pool *pgxpool.Pool, project uuid.UUID) []string {
	t.Helper()
	rows, err := pool.Query(t.Context(), `SELECT line FROM (
			SELECT 'group ' || id || ' ' || desired_state AS line FROM deployment_groups WHERE project_id = $1
			UNION ALL SELECT 'deployment ' || id || ' ' || desired_state FROM deployments WHERE project_id = $1
			UNION ALL SELECT 'session ' || id || ' ' || desired_state FROM sessions WHERE project_id = $1
			UNION ALL SELECT 'network ' || id || ' ' || COALESCE(desired_state, '-') FROM networks WHERE project_id = $1
			UNION ALL SELECT 'card ' || id FROM model_cards WHERE project_id = $1
			UNION ALL SELECT 'node ' || e.entity_id FROM virtual_entities e JOIN model_cards m ON m.id = e.entity_id WHERE m.project_id = $1
			UNION ALL SELECT 'vfolder ' || id || ' ' || COALESCE(desired_state, '-') FROM vfolders WHERE project_id = $1
		) x ORDER BY line`, project)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// desired reads the desired_state of the row of id, whichever of the tables holds it.
func desired(t *testing.T, pool *pgxpool.Pool, id uuid.UUID) string {
	t.Helper()
	var out string
	if err := pool.QueryRow(t.Context(), `SELECT COALESCE(desired_state, '') FROM (
			SELECT id, desired_state FROM deployment_groups
			UNION ALL SELECT id, desired_state FROM deployments
			UNION ALL SELECT id, desired_state FROM sessions
			UNION ALL SELECT id, desired_state FROM networks
			UNION ALL SELECT id, desired_state FROM vfolders
		) x WHERE id = $1`, id).Scan(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

func requestRecords(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM transition_history WHERE category = 'desired_state'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestRequestChildrenChangesOnlyTheChildrenOfAPurgingProject(t *testing.T) {
	pool := dbtest.New(t)
	s, err := newStore(t, pool)
	if err != nil {
		t.Fatal(err)
	}
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())
	in := newShared(t, pool)
	purging, ready, deleted := newProject(t, pool, in.domain, true), newProject(t, pool, in.domain, false), newProject(t, pool, in.domain, false)
	exec(t, pool, `UPDATE projects SET state = 'deleted', deleted_at = now() WHERE id = $1`, deleted)
	c := in.children(t, purging)
	others := map[uuid.UUID][]string{}
	for _, p := range []uuid.UUID{ready, deleted} {
		in.children(t, p)
		others[p] = requests(t, pool, p)
	}
	ids := []entity.ProjectID{
		entity.NewID[entity.ProjectKind](purging), entity.NewID[entity.ProjectKind](ready), entity.NewID[entity.ProjectKind](deleted),
	}
	only := ids[:1]

	candidates, err := s.RequestChildrenCandidates(ctx, time.Second, time.Hour, 10)
	if err != nil || !slices.Equal(candidates, only) {
		t.Fatalf("candidates = %v, %v, want %v", candidates, err, only)
	}
	changed, err := s.RequestChildren(ctx, ids)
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
		if got := desired(t, pool, w.id); got != w.want {
			t.Errorf("%s desired_state = %q, want %q", w.name, got, w.want)
		}
	}
	var cards, nodes int
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM model_cards WHERE id = $1), (SELECT count(*) FROM virtual_entities WHERE entity_type = 'model_card' AND entity_id = $1)`, c.card).Scan(&cards, &nodes); err != nil {
		t.Fatal(err)
	}
	if cards != 0 || nodes != 0 {
		t.Errorf("model card rows = %d, nodes = %d, want 0 and 0", cards, nodes)
	}
	for p, before := range others {
		if got := requests(t, pool, p); !slices.Equal(got, before) {
			t.Errorf("the children of %s changed: %v, want %v", p, got, before)
		}
	}
	// The group, the deployment, the session, the network and three vfolders.
	records := requestRecords(t, pool)
	if records != 7 {
		t.Errorf("desired_state records = %d, want 7", records)
	}

	changed, err = s.RequestChildren(ctx, ids)
	if err != nil || len(changed) != 0 {
		t.Fatalf("a second request changed %v, %v", changed, err)
	}
	if got := requestRecords(t, pool); got != records {
		t.Fatalf("desired_state records = %d, want %d", got, records)
	}
	candidates, err = s.RequestChildrenCandidates(ctx, time.Second, time.Hour, 10)
	if err != nil || len(candidates) != 0 {
		t.Fatalf("candidates = %v, %v, want none", candidates, err)
	}

	// A vfolder is asked once its creation ended.
	exec(t, pool, `UPDATE vfolders SET state = 'failed' WHERE id = $1`, c.creating)
	candidates, err = s.RequestChildrenCandidates(ctx, time.Second, time.Hour, 10)
	if err != nil || !slices.Equal(candidates, only) {
		t.Fatalf("candidates = %v, %v, want %v", candidates, err, only)
	}
	if changed, err = s.RequestChildren(ctx, only); err != nil || !slices.Equal(changed, only) {
		t.Fatalf("changed = %v, %v, want %v", changed, err, only)
	}
	if got := desired(t, pool, c.creating); got != "purged" {
		t.Fatalf("desired_state of the created vfolder = %q, want purged", got)
	}
}
