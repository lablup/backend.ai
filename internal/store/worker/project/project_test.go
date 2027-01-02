package workerproject_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
	workerproject "github.com/lablup/backend.ai/internal/store/worker/project"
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

// noDeployments and noSessions stand for the operations a purge does not call.
type noDeployments struct{ t *testing.T }

func (d noDeployments) Terminate(context.Context, pgx.Tx, entity.DeploymentID) error {
	d.t.Error("a deployment was asked to terminate")
	return errors.New("not expected")
}

type noSessions struct{ t *testing.T }

func (s noSessions) Terminate(context.Context, pgx.Tx, []entity.SessionID, bool) error {
	s.t.Error("sessions were asked to end")
	return errors.New("not expected")
}

// newStore returns a store for the purge, which ends no deployment and no session.
func newStore(t *testing.T, pool *pgxpool.Pool) (*workerproject.Store, error) {
	t.Helper()
	wake, err := wakeup.New(pool, wakeup.Options{Interval: 10 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	return workerproject.New(workerproject.Deps{
		Pool: pool, Wake: wake, Deployments: noDeployments{t}, Sessions: noSessions{t}}, workerproject.Options{})
}

func newDomain(t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()
	return scan(t, pool, `INSERT INTO domains (name, state) VALUES ($1, 'ready') RETURNING id`, "home-"+tail())
}

// newUser makes a ready user of the domain.
func newUser(t *testing.T, pool *pgxpool.Pool, domain uuid.UUID) uuid.UUID {
	t.Helper()
	name := "u" + tail()
	exec(t, pool, `INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ($1::text, 0, 0, 0, 0)`, name)
	return scan(t, pool, `WITH rp AS (INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id),
		sp AS (INSERT INTO storage_policies (name) VALUES (gen_random_uuid()::text) RETURNING id)
		INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id, state, desired_state, deleted_at)
		SELECT $1::text, $1::text||'@example.com', $2, 'user', $1::text, false, rp.id, sp.id, 'ready', NULL, NULL FROM rp, sp
		RETURNING id`, name, domain)
}

func newProject(t *testing.T, pool *pgxpool.Pool, domain uuid.UUID, purging bool) uuid.UUID {
	t.Helper()
	policy := "pp" + tail()
	exec(t, pool, `INSERT INTO project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ($1, 0, 0, 0)`, policy)
	if purging {
		return scan(t, pool, `INSERT INTO projects (name, total_resource_slots, allowed_vfolder_hosts, resource_policy, type, domain_id, state, desired_state, deleted_at)
			VALUES ($1, '{}', '{}', $2, 'general', $3, 'purging', 'purged', now()) RETURNING id`, "p"+tail(), policy, domain)
	}
	return scan(t, pool, `INSERT INTO projects (name, total_resource_slots, allowed_vfolder_hosts, resource_policy, type, domain_id)
		VALUES ($1, '{}', '{}', $2, 'general', $3) RETURNING id`, "p"+tail(), policy, domain)
}

func TestPurgeWaitsForASessionGroupThatAReplicaGroupNames(t *testing.T) {
	pool := dbtest.New(t)
	s, err := newStore(t, pool)
	if err != nil {
		t.Fatal(err)
	}
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())
	domain := newDomain(t, pool)
	owner := newUser(t, pool, domain)
	purging, other := newProject(t, pool, domain, true), newProject(t, pool, domain, false)
	group := scan(t, pool, `INSERT INTO session_groups (project_id, owner_user_id, placement_direction, placement_enforcement) VALUES ($1, $2, 'spread', 'preferred') RETURNING id`, purging, owner)
	profile := scan(t, pool, `INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES ($1, 'fifo', '{}') RETURNING id`, "sp"+tail())
	resourceGroup := scan(t, pool, `INSERT INTO resource_groups (name, scheduling_profile_id) VALUES ($1, $2) RETURNING id`, "rg"+tail(), profile)
	deployment := scan(t, pool, `INSERT INTO deployments (name, owner_id, project_id, domain_id, resource_group_id, state, state_changed_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, 'ready', now(), now()) RETURNING id`, "d"+tail(), owner, other, domain, resourceGroup)
	exec(t, pool, `INSERT INTO replica_groups (deployment_id, session_group_id, state, state_changed_at) VALUES ($1, $2, 'ready', now())`, deployment, group)
	res, err := s.Purge(ctx, []entity.ProjectID{entity.NewID[entity.ProjectKind](purging)})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Purged) != 0 || len(res.WithChildren) != 1 {
		t.Fatalf("purged = %v, with children = %v, want the project to wait", res.Purged, res.WithChildren)
	}
}

func TestPurgeWaitsForADeploymentGroup(t *testing.T) {
	pool := dbtest.New(t)
	s, err := newStore(t, pool)
	if err != nil {
		t.Fatal(err)
	}
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())
	domain := newDomain(t, pool)
	owner := newUser(t, pool, domain)
	purging := newProject(t, pool, domain, true)
	exec(t, pool, `INSERT INTO deployment_groups (project_id, owner_id, name, state, terminated_at) VALUES ($1, $2, $3, 'terminated', now())`, purging, owner, "g"+tail())
	res, err := s.Purge(ctx, []entity.ProjectID{entity.NewID[entity.ProjectKind](purging)})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Purged) != 0 || len(res.WithChildren) != 1 {
		t.Fatalf("purged = %v, with children = %v, want the project to wait", res.Purged, res.WithChildren)
	}
}

func TestPurgeDeletesTheSessionGroupsOfAProject(t *testing.T) {
	pool := dbtest.New(t)
	s, err := newStore(t, pool)
	if err != nil {
		t.Fatal(err)
	}
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())
	domain := newDomain(t, pool)
	owner := newUser(t, pool, domain)
	purging := newProject(t, pool, domain, true)
	group := scan(t, pool, `INSERT INTO session_groups (project_id, owner_user_id, placement_direction, placement_enforcement) VALUES ($1, $2, 'spread', 'preferred') RETURNING id`, purging, owner)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := graph.New().ProvisionGlobal(ctx, tx, entity.NewID[entity.SessionGroupKind](group).Runtime()); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	res, err := s.Purge(ctx, []entity.ProjectID{entity.NewID[entity.ProjectKind](purging)})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Purged) != 1 {
		t.Fatalf("purged = %v, with children = %v", res.Purged, res.WithChildren)
	}
	var rows, nodes int
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM session_groups WHERE id = $1), (SELECT count(*) FROM virtual_entities WHERE entity_type = 'session_group' AND entity_id = $1)`, group).Scan(&rows, &nodes); err != nil {
		t.Fatal(err)
	}
	if rows != 0 || nodes != 0 {
		t.Fatalf("session group rows = %d, nodes = %d, want 0 and 0", rows, nodes)
	}
}

// recipeRows counts the recipes and their nodes that are left.
const recipeRows = `SELECT (SELECT count(*) FROM recipes WHERE id = $1), (SELECT count(*) FROM virtual_entities WHERE entity_type = 'recipe' AND entity_id = $1)`

func TestPurgeDeletesTheRecipesOfAProject(t *testing.T) {
	pool := dbtest.New(t)
	s, err := newStore(t, pool)
	if err != nil {
		t.Fatal(err)
	}
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())
	purging := newProject(t, pool, newDomain(t, pool), true)
	recipe := scan(t, pool, `INSERT INTO recipes (name, kind, scope_type, project_id) VALUES ('r', 'session', 'project', $1) RETURNING id`, purging)
	exec(t, pool, `INSERT INTO virtual_entities (entity_type, entity_id) VALUES ('recipe', $1)`, recipe)
	res, err := s.Purge(ctx, []entity.ProjectID{entity.NewID[entity.ProjectKind](purging)})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Purged) != 1 {
		t.Fatalf("purged = %v, with children = %v", res.Purged, res.WithChildren)
	}
	var rows, nodes int
	if err := pool.QueryRow(ctx, recipeRows, recipe).Scan(&rows, &nodes); err != nil {
		t.Fatal(err)
	}
	if rows != 0 || nodes != 0 {
		t.Fatalf("recipe rows = %d, nodes = %d, want 0 and 0", rows, nodes)
	}
}
