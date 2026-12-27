package workeruser_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
	workeruser "github.com/lablup/backend.ai/internal/store/worker/user"
)

func tail() string {
	s := uuid.Must(uuid.NewV7()).String()
	return s[len(s)-8:]
}

func exec(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func scan(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := pool.QueryRow(t.Context(), sql, args...).Scan(&id); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return id
}

func newDomain(t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()
	return scan(t, pool, `INSERT INTO domains (name, state) VALUES ($1, 'ready') RETURNING id`, "home-"+tail())
}

// newUser makes a user of the domain in the state purging with its purge requested.
func newUser(t *testing.T, pool *pgxpool.Pool, domain uuid.UUID) uuid.UUID {
	t.Helper()
	name := "u" + tail()
	exec(t, pool, `INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ($1::text, 0, 0, 0, 0)`, name)
	return scan(t, pool, `WITH rp AS (INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id),
		sp AS (INSERT INTO storage_policies (name) VALUES (gen_random_uuid()::text) RETURNING id)
		INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id, state, desired_state, deleted_at)
		SELECT $1::text, $1::text||'@example.com', $2, 'user', $1::text, false, rp.id, sp.id, 'purging', 'purged', now() FROM rp, sp
		RETURNING id`, name, domain)
}

func newProject(t *testing.T, pool *pgxpool.Pool, domain uuid.UUID) uuid.UUID {
	t.Helper()
	policy := "pp" + tail()
	exec(t, pool, `INSERT INTO project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ($1, 0, 0, 0)`, policy)
	return scan(t, pool, `INSERT INTO projects (name, total_resource_slots, allowed_vfolder_hosts, resource_policy, type, domain_id)
		VALUES ($1, '{}', '{}', $2, 'general', $3) RETURNING id`, "p"+tail(), policy, domain)
}

func TestPurgeDeletesAUserThatHasAKeypair(t *testing.T) {
	pool := dbtest.New(t)
	s, err := workeruser.New(pool, notifier(t, pool))
	if err != nil {
		t.Fatal(err)
	}
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())
	id := newUser(t, pool, newDomain(t, pool))
	policy := "kp" + tail()
	exec(t, pool, `INSERT INTO keypair_resource_policies (name, default_for_unspecified, total_resource_slots, max_concurrent_sessions, max_containers_per_session, idle_timeout, allowed_vfolder_hosts)
		VALUES ($1, 'UNLIMITED', '{}', 1, 1, 1, '{}')`, policy)
	exec(t, pool, `INSERT INTO keypairs (access_key, secret_key, is_active, "user", resource_policy) VALUES ($1, 'secret', true, $2, $3)`, "AK"+tail(), id, policy)
	res, err := s.Purge(ctx, []entity.UserID{entity.NewID[entity.UserKind](id)})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Purged) != 1 {
		t.Fatalf("purged = %v, with children = %v", res.Purged, res.WithChildren)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM keypairs WHERE "user" = $1`, id).Scan(&n); err != nil || n != 0 {
		t.Fatalf("keypairs left = %d, %v", n, err)
	}
}

func TestPurgeWaitsForASessionGroupThatAReplicaGroupNames(t *testing.T) {
	pool := dbtest.New(t)
	s, err := workeruser.New(pool, notifier(t, pool))
	if err != nil {
		t.Fatal(err)
	}
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())
	domain := newDomain(t, pool)
	owner, other := newUser(t, pool, domain), newUser(t, pool, domain)
	project := newProject(t, pool, domain)
	group := scan(t, pool, `INSERT INTO session_groups (project_id, owner_user_id, placement_direction, placement_enforcement) VALUES ($1, $2, 'spread', 'preferred') RETURNING id`, project, owner)
	profile := scan(t, pool, `INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES ($1, 'fifo', '{}') RETURNING id`, "sp"+tail())
	resourceGroup := scan(t, pool, `INSERT INTO resource_groups (name, scheduling_profile_id) VALUES ($1, $2) RETURNING id`, "rg"+tail(), profile)
	deployment := scan(t, pool, `INSERT INTO deployments (name, owner_id, project_id, open_to_public, domain_id, resource_group_id, state, state_changed_at, updated_at)
		VALUES ($1, $2, $3, false, $4, $5, 'ready', now(), now()) RETURNING id`, "d"+tail(), other, project, domain, resourceGroup)
	exec(t, pool, `INSERT INTO replica_groups (deployment_id, session_group_id, state, state_changed_at) VALUES ($1, $2, 'ready', now())`, deployment, group)
	res, err := s.Purge(ctx, []entity.UserID{entity.NewID[entity.UserKind](owner)})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Purged) != 0 || len(res.WithChildren) != 1 {
		t.Fatalf("purged = %v, with children = %v, want the user to wait", res.Purged, res.WithChildren)
	}
}

func TestPurgeWaitsForADeploymentGroup(t *testing.T) {
	pool := dbtest.New(t)
	s, err := workeruser.New(pool, notifier(t, pool))
	if err != nil {
		t.Fatal(err)
	}
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())
	domain := newDomain(t, pool)
	owner := newUser(t, pool, domain)
	project := newProject(t, pool, domain)
	exec(t, pool, `INSERT INTO deployment_groups (project_id, owner_id, name, state, terminated_at) VALUES ($1, $2, $3, 'terminated', now())`, project, owner, "g"+tail())
	res, err := s.Purge(ctx, []entity.UserID{entity.NewID[entity.UserKind](owner)})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Purged) != 0 || len(res.WithChildren) != 1 {
		t.Fatalf("purged = %v, with children = %v, want the user to wait", res.Purged, res.WithChildren)
	}
}

func TestRequestChildrenWakesTheProjectMachine(t *testing.T) {
	pool := dbtest.New(t)
	s, err := workeruser.New(pool, notifier(t, pool))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(requestctx.WithActor(t.Context(), requestctx.WorkerActor()), time.Minute)
	defer cancel()
	domain := newDomain(t, pool)
	owner := newUser(t, pool, domain)
	project := newProject(t, pool, domain)
	exec(t, pool, `UPDATE projects SET type = 'personal', creator_id = $1 WHERE id = $2`, owner, project)
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, `LISTEN `+wakeup.Channel); err != nil {
		t.Fatal(err)
	}
	changed, err := s.RequestChildren(ctx, []entity.UserID{entity.NewID[entity.UserKind](owner)})
	if err != nil || len(changed) != 1 {
		t.Fatalf("changed = %v, %v", changed, err)
	}
	n, err := conn.Conn().WaitForNotification(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n.Payload != "project" {
		t.Fatalf("payload = %q, want project", n.Payload)
	}
}

// notifier returns a wake-up notifier that sends every 10ms until the test ends.
func notifier(t *testing.T, pool *pgxpool.Pool) *wakeup.Notifier {
	t.Helper()
	n, err := wakeup.New(pool, wakeup.Options{Interval: 10 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = n.Run(t.Context())
	}()
	t.Cleanup(func() { <-done })
	return n
}

func TestPurgeDeletesTheAppConfigFragmentsOfTheUser(t *testing.T) {
	pool := dbtest.New(t)
	s, err := workeruser.New(pool, notifier(t, pool))
	if err != nil {
		t.Fatal(err)
	}
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())
	id := newUser(t, pool, newDomain(t, pool))
	exec(t, pool, `INSERT INTO virtual_entities (entity_type, entity_id) VALUES ('user', $1)`, id)
	exec(t, pool, `INSERT INTO app_config_definitions (name) VALUES ('theme')`)
	exec(t, pool, `INSERT INTO app_config_allow_list (definition_id, scope_type, rank) SELECT id, 'user', 0 FROM app_config_definitions WHERE name = 'theme'`)
	exec(t, pool, `INSERT INTO app_config_fragments (definition_id, scope_type, scope_id, settings) SELECT id, 'user', $1, '{}' FROM app_config_definitions WHERE name = 'theme'`, id)
	exec(t, pool, `INSERT INTO virtual_entities (entity_type, entity_id) SELECT 'app_config_fragment', id FROM app_config_fragments`)
	res, err := s.Purge(ctx, []entity.UserID{entity.NewID[entity.UserKind](id)})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Purged) != 1 {
		t.Fatalf("purged = %v, with children = %v", res.Purged, res.WithChildren)
	}
	var users, fragments, nodes int
	err = pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM users WHERE id = $1), (SELECT count(*) FROM app_config_fragments),
		(SELECT count(*) FROM virtual_entities WHERE entity_id = $1 OR entity_type = 'app_config_fragment')`, id).Scan(&users, &fragments, &nodes)
	if err != nil {
		t.Fatal(err)
	}
	if users != 0 || fragments != 0 || nodes != 0 {
		t.Fatalf("user rows = %d, fragments = %d, nodes = %d, want 0 each", users, fragments, nodes)
	}
}

func TestPurgeDeletesTheRecipesOfAUserScopeAndKeepsTheOthersTheUserMade(t *testing.T) {
	pool := dbtest.New(t)
	s, err := workeruser.New(pool, notifier(t, pool))
	if err != nil {
		t.Fatal(err)
	}
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())
	domain := newDomain(t, pool)
	id, project := newUser(t, pool, domain), newProject(t, pool, domain)
	own := scan(t, pool, `INSERT INTO recipes (name, kind, scope_type, user_id, creator_id) VALUES ('r', 'session', 'user', $1, $1) RETURNING id`, id)
	public := scan(t, pool, `INSERT INTO recipes (name, kind, scope_type, creator_id) VALUES ('r', 'session', 'public', $1) RETURNING id`, id)
	shared := scan(t, pool, `INSERT INTO recipes (name, kind, scope_type, project_id, creator_id) VALUES ('r', 'session', 'project', $1, $2) RETURNING id`, project, id)
	exec(t, pool, `INSERT INTO virtual_entities (entity_type, entity_id) SELECT 'recipe', unnest($1::uuid[])`, []uuid.UUID{own, public, shared})
	res, err := s.Purge(ctx, []entity.UserID{entity.NewID[entity.UserKind](id)})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Purged) != 1 {
		t.Fatalf("purged = %v, with children = %v", res.Purged, res.WithChildren)
	}
	var owned, ownNodes, kept, keptNodes int
	err = pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM recipes WHERE id = $1),
		(SELECT count(*) FROM virtual_entities WHERE entity_type = 'recipe' AND entity_id = $1),
		(SELECT count(*) FROM recipes WHERE id = ANY($2) AND creator_id IS NULL),
		(SELECT count(*) FROM virtual_entities WHERE entity_type = 'recipe' AND entity_id = ANY($2))`,
		own, []uuid.UUID{public, shared}).Scan(&owned, &ownNodes, &kept, &keptNodes)
	if err != nil {
		t.Fatal(err)
	}
	if owned != 0 || ownNodes != 0 || kept != 2 || keptNodes != 2 {
		t.Fatalf("own recipe rows = %d, nodes = %d, kept without creator = %d, nodes = %d, want 0, 0, 2, 2", owned, ownNodes, kept, keptNodes)
	}
}
