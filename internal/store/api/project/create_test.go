package projectstore_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/project"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	projectstore "github.com/lablup/backend.ai/internal/store/api/project"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// newCreateStore returns a store on a database that has the default policies of a project,
// with the permission graph node of each.
func newCreateStore(t *testing.T) (*projectstore.Store, entity.DomainID) {
	t.Helper()
	pool := dbtest.New(t)
	for _, q := range []string{
		`INSERT INTO resource_policies (name, is_user_default, is_project_default, default_for_unspecified) VALUES ('project-default', false, true, 'UNLIMITED')`,
		`INSERT INTO storage_policies (name, is_user_default, is_project_default) VALUES ('project-default', false, true)`,
	} {
		if _, err := pool.Exec(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	var rp, sp uuid.UUID
	if err := tx.QueryRow(t.Context(), `SELECT id FROM resource_policies WHERE is_project_default`).Scan(&rp); err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRow(t.Context(), `SELECT id FROM storage_policies WHERE is_project_default`).Scan(&sp); err != nil {
		t.Fatal(err)
	}
	for _, id := range []entity.RuntimeID{entity.NewID[entity.ResourcePolicyKind](rp).Runtime(), entity.NewID[entity.StoragePolicyKind](sp).Runtime()} {
		if err := graph.New().ProvisionIn(t.Context(), tx, id, []entity.RuntimeID{singletons.Global}); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(t.Context()); err != nil {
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
	return s, newDomain(t, pool)
}

func TestPartialBulkCreateAnswersEachItem(t *testing.T) {
	s, d := newCreateStore(t)
	name := "p" + suffix()
	res, err := s.PartialBulkCreate(adminCtx(), []project.CreateInput{
		{DomainID: d, Name: name},
		{DomainID: d, Name: name},
		{DomainID: d, Name: name + "-other"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Successes) != 2 || len(res.Failed) != 1 || res.Failed[0].ID != 1 {
		t.Fatalf("successes = %d, failed = %+v, want 2 successes and item 1 failed", len(res.Successes), res.Failed)
	}
	var ec *errcode.Error
	if !errors.As(res.Failed[0].Err, &ec) || ec.Kind != errcode.Conflict {
		t.Fatalf("the duplicate item = %v, want conflict", res.Failed[0].Err)
	}
	for _, p := range res.Successes {
		got, err := s.Get(adminCtx(), p.ID)
		if err != nil || got.Name != p.Name {
			t.Fatalf("get %s = %+v, %v", p.Name, got, err)
		}
	}
}

func TestPartialBulkCreateRejectsNoItemAndTooManyItems(t *testing.T) {
	s, _ := newCreateStore(t)
	for name, items := range map[string][]project.CreateInput{
		"no item":        nil,
		"over the limit": make([]project.CreateInput, project.MaxBulkItems+1),
	} {
		_, err := s.PartialBulkCreate(adminCtx(), items)
		var ec *errcode.Error
		if !errors.As(err, &ec) || ec.Kind != errcode.InvalidInput {
			t.Errorf("%s: err = %v, want bad request", name, err)
		}
	}
}
