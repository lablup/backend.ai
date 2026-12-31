package projectstore_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/project"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/clientipmasking/clientipmaskingstoretest"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	projectstore "github.com/lablup/backend.ai/internal/store/api/project"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

func TestUpdateMovesTheSharesOfTheChangedPolicies(t *testing.T) {
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	s, err := projectstore.New(projectstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: clientipmaskingstoretest.Recorder(t), Positions: writepos.New()},
		Graph:    graph.New(),
		History:  history.New(),
		Wakeup:   wake{},
	})
	if err != nil {
		t.Fatal(err)
	}
	policy := func(name string) entity.ResourcePolicyID {
		var id uuid.UUID
		err := pool.QueryRow(t.Context(), `INSERT INTO resource_policies (name, is_user_default, is_project_default, default_for_unspecified) VALUES ($1, false, false, 'UNLIMITED') RETURNING id`, name+suffix()).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		tx, err := pool.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(t.Context()) }()
		pid := entity.NewID[entity.ResourcePolicyKind](id)
		if err := graph.New().ProvisionIn(t.Context(), tx, pid.Runtime(), []entity.RuntimeID{singletons.Global}); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(t.Context()); err != nil {
			t.Fatal(err)
		}
		return pid
	}
	legacy := "pp" + suffix()
	if _, err := pool.Exec(t.Context(), `INSERT INTO project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ($1, 0, 0, 0)`, legacy); err != nil {
		t.Fatal(err)
	}
	first, second := policy("first-"), policy("second-")
	d := newDomain(t, pool)
	var id uuid.UUID
	err = pool.QueryRow(t.Context(), `INSERT INTO projects (domain_id, name, type, state, total_resource_slots, allowed_vfolder_hosts, resource_policy, resource_policy_id)
		VALUES ($1, 'p-'||$2::text, 'general', 'ready', '{}', '{}', $3, $4) RETURNING id`, d.UUID(), suffix(), legacy, first.UUID()).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	pid := entity.NewID[entity.ProjectKind](id)
	err = pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
		if err := graph.New().ProvisionIn(t.Context(), tx, pid.Runtime(), []entity.RuntimeID{d.Runtime()}); err != nil {
			return err
		}
		return graph.New().ResetShare(t.Context(), tx, graph.Link{Scope: pid.Runtime(), Entity: first.Runtime()}, rbac.PermissionRead)
	})
	if err != nil {
		t.Fatal(err)
	}
	reaches := func(policy entity.ResourcePolicyID) bool {
		tx, err := pool.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(t.Context()) }()
		got, err := graph.New().Reached(t.Context(), tx, pid.Runtime(), []entity.RuntimeID{policy.Runtime()})
		if err != nil {
			t.Fatal(err)
		}
		return len(got) == 1
	}
	if !reaches(first) {
		t.Fatal("the project does not hold its resource policy")
	}
	if _, err := s.Update(adminCtx(), pid, project.UpdateInput{ResourcePolicyID: patch.Set(second)}); err != nil {
		t.Fatal(err)
	}
	if reaches(first) || !reaches(second) {
		t.Fatalf("after the update: holds first %v, holds second %v, want only the second", reaches(first), reaches(second))
	}
}

// A user on a project holds the capped own row of the share the join writes, and the searches
// by user and of the acting user find the project through it.
func TestSearchesFindTheProjectsOfAJoinedUser(t *testing.T) {
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	s, err := projectstore.New(projectstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: clientipmaskingstoretest.Recorder(t), Positions: writepos.New()},
		Graph:    graph.New(),
		History:  history.New(),
		Wakeup:   wake{},
	})
	if err != nil {
		t.Fatal(err)
	}
	d := newDomain(t, pool)
	legacy := "pp" + suffix()
	if _, err := pool.Exec(t.Context(), `INSERT INTO project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ($1, 0, 0, 0)`, legacy); err != nil {
		t.Fatal(err)
	}
	var projectUUID, userUUID uuid.UUID
	err = pool.QueryRow(t.Context(), `INSERT INTO projects (domain_id, name, type, state, total_resource_slots, allowed_vfolder_hosts, resource_policy)
		VALUES ($1, 'p-'||$2::text, 'general', 'ready', '{}', '{}', $3) RETURNING id`, d.UUID(), suffix(), legacy).Scan(&projectUUID)
	if err != nil {
		t.Fatal(err)
	}
	err = pool.QueryRow(t.Context(), `WITH up AS (INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ('up-'||$2::text, 0, 0, 0, 0) RETURNING name),
		rp AS (INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id),
		sp AS (INSERT INTO storage_policies (name) VALUES (gen_random_uuid()::text) RETURNING id)
		INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id)
		SELECT 'u-'||gen_random_uuid()::text, gen_random_uuid()::text||'@example.com', $1, 'user', up.name, false, rp.id, sp.id FROM up, rp, sp RETURNING id`, d.UUID(), suffix()).Scan(&userUUID)
	if err != nil {
		t.Fatal(err)
	}
	pid, uid := entity.NewID[entity.ProjectKind](projectUUID), entity.NewID[entity.UserKind](userUUID)
	err = pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
		for _, n := range []entity.RuntimeID{pid.Runtime(), uid.Runtime()} {
			if err := graph.New().ProvisionIn(t.Context(), tx, n, []entity.RuntimeID{d.Runtime()}); err != nil {
				return err
			}
		}
		return graph.New().ResetShare(t.Context(), tx, graph.Link{Scope: pid.Runtime(), Entity: uid.Runtime()}, rbac.PermissionRead)
	})
	if err != nil {
		t.Fatal(err)
	}
	scoped, err := s.ScopedSearch(adminCtx(), []project.Scope{project.UserScope(uid)}, project.SearchInput{})
	if err != nil {
		t.Fatal(err)
	}
	if scoped.Total != 1 || scoped.Items[0].ID != pid {
		t.Fatalf("scoped search by the user = %+v, want the project", scoped.Items)
	}
	as := requestctx.ActorUser{ID: uid, Role: rbac.Superadmin}
	mine, err := s.MySearch(requestctx.WithActor(adminCtx(), requestctx.UserActor(as, as)), project.SearchInput{})
	if err != nil {
		t.Fatal(err)
	}
	if mine.Total != 1 || mine.Items[0].ID != pid {
		t.Fatalf("my search = %+v, want the project", mine.Items)
	}
}
