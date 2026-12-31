package projectstore_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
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

// createEnv is a domain and the context of a superadmin request.
type createEnv struct {
	domain entity.DomainID
	ctx    context.Context
}

// newCreateStore returns a store on a database that has the default policies of a project,
// with the permission graph node of each, a domain, and the context of a superadmin
// that is a row of users (projects.creator_id and user_write_positions refer to it).
func newCreateStore(t *testing.T) (*projectstore.Store, createEnv) {
	t.Helper()
	return newCreateStoreOn(t, dbtest.New(t), true)
}

// newCreateStoreOn is newCreateStore on pool. With own false the default policies are the ones the
// migrations made.
func newCreateStoreOn(t *testing.T, pool *pgxpool.Pool, own bool) (*projectstore.Store, createEnv) {
	t.Helper()
	for _, q := range []string{
		`UPDATE resource_policies SET is_user_default = false, is_project_default = false`,
		`UPDATE storage_policies SET is_user_default = false, is_project_default = false`,
		`INSERT INTO resource_policies (name, is_user_default, is_project_default, default_for_unspecified) VALUES ('project-default', false, true, 'UNLIMITED')`,
		`INSERT INTO storage_policies (name, is_user_default, is_project_default) VALUES ('project-default', false, true)`,
	} {
		if !own {
			break
		}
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
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: clientipmaskingstoretest.Recorder(t), Positions: writepos.New()},
		Graph:    graph.New(),
		History:  history.New(),
		Wakeup:   wake{},
	})
	if err != nil {
		t.Fatal(err)
	}
	d := newDomain(t, pool)
	return s, createEnv{domain: d, ctx: newAdminCtx(t, pool, d)}
}

// newAdminCtx adds a user to the domain and returns the context of a superadmin request by it.
func newAdminCtx(t *testing.T, pool *pgxpool.Pool, d entity.DomainID) context.Context {
	t.Helper()
	var id uuid.UUID
	err := pool.QueryRow(t.Context(), `WITH up AS (INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ('up-'||$2::text, 0, 0, 0, 0) RETURNING name),
		rp AS (INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id),
		sp AS (INSERT INTO storage_policies (name) VALUES (gen_random_uuid()::text) RETURNING id)
		INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id)
		SELECT 'u-'||gen_random_uuid()::text, gen_random_uuid()::text||'@example.com', $1, 'user', up.name, false, rp.id, sp.id FROM up, rp, sp RETURNING id`, d.UUID(), suffix()).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	u := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](id), Role: rbac.Superadmin}
	return requestctx.WithActor(adminCtx(), requestctx.UserActor(u, u))
}

func TestPartialBulkCreateAnswersEachItem(t *testing.T) {
	s, e := newCreateStore(t)
	d, ctx := e.domain, e.ctx
	name := "p" + suffix()
	res, err := s.PartialBulkCreate(ctx, []project.CreateInput{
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
		got, err := s.Get(ctx, p.ID)
		if err != nil || got.Name != p.Name {
			t.Fatalf("get %s = %+v, %v", p.Name, got, err)
		}
	}
}

func TestPartialBulkCreateRejectsNoItemAndTooManyItems(t *testing.T) {
	s, e := newCreateStore(t)
	ctx := e.ctx
	for name, items := range map[string][]project.CreateInput{
		"no item":        nil,
		"over the limit": make([]project.CreateInput, project.MaxBulkItems+1),
	} {
		_, err := s.PartialBulkCreate(ctx, items)
		var ec *errcode.Error
		if !errors.As(err, &ec) || ec.Kind != errcode.InvalidInput {
			t.Errorf("%s: err = %v, want bad request", name, err)
		}
	}
}

// With no policy given, a project made on a fresh database takes the default policies that the
// migrations made.
func TestCreateTakesTheDefaultPoliciesOfTheMigrations(t *testing.T) {
	pool := dbtest.New(t)
	s, e := newCreateStoreOn(t, pool, false)
	p, err := s.Create(e.ctx, project.CreateInput{DomainID: e.domain, Name: "p" + suffix()})
	if err != nil {
		t.Fatal(err)
	}
	if p.ResourcePolicyID == nil || p.StoragePolicyID == nil {
		t.Fatalf("policies = %v and %v, want both set", p.ResourcePolicyID, p.StoragePolicyID)
	}
	var names string
	if err := pool.QueryRow(t.Context(), `SELECT (SELECT name FROM resource_policies WHERE id = $1) || ',' || (SELECT name FROM storage_policies WHERE id = $2)`,
		p.ResourcePolicyID.UUID(), p.StoragePolicyID.UUID()).Scan(&names); err != nil {
		t.Fatal(err)
	}
	if names != "default,default" {
		t.Fatalf("policies = %s, want default,default", names)
	}
}
