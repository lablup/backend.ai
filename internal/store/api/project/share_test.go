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
	"github.com/lablup/backend.ai/internal/store/api/audit"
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
		Pools:     db.NewPools(pool, nil, nil, ""),
		Gate:      rbacstore.NewGate(rbacstore.NewReader(), singletons),
		Audit:     audit.New(),
		Graph:     graph.New(),
		History:   history.New(),
		Positions: writepos.New(),
		Wakeup:    wake{},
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
	p := struct{ ID entity.ProjectID }{ID: entity.NewID[entity.ProjectKind](id)}
	err = pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
		if err := graph.New().ProvisionIn(t.Context(), tx, p.ID.Runtime(), []entity.RuntimeID{d.Runtime()}); err != nil {
			return err
		}
		return graph.New().ResetShare(t.Context(), tx, graph.Link{Scope: p.ID.Runtime(), Entity: first.Runtime()}, rbac.PermissionRead)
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
		got, err := graph.New().Reached(t.Context(), tx, p.ID.Runtime(), []entity.RuntimeID{policy.Runtime()})
		if err != nil {
			t.Fatal(err)
		}
		return len(got) == 1
	}
	if !reaches(first) {
		t.Fatal("the project does not hold its resource policy")
	}
	if _, err := s.Update(adminCtx(), p.ID, project.UpdateInput{ResourcePolicyID: patch.Set(second)}); err != nil {
		t.Fatal(err)
	}
	if reaches(first) || !reaches(second) {
		t.Fatalf("after the update: holds first %v, holds second %v, want only the second", reaches(first), reaches(second))
	}
}
