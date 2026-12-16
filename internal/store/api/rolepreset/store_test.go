package rolepresetstore_test

import (
	"context"
	"net/netip"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/permission"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/rolepreset"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	rolepresetstore "github.com/lablup/backend.ai/internal/store/api/rolepreset"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

type wake struct{}

func (wake) Notify(entity.Type) {}

type env struct {
	pool    *pgxpool.Pool
	presets *rolepresetstore.Store
	admin   context.Context
}

func newEnv(t *testing.T) env {
	t.Helper()
	pool := dbtest.New(t)
	for _, q := range []string{
		`INSERT INTO resource_policies (name, is_user_default, is_project_default, default_for_unspecified) VALUES ('user-default', true, false, 'UNLIMITED'), ('project-default', false, true, 'UNLIMITED')`,
		`INSERT INTO storage_policies (name, is_user_default, is_project_default) VALUES ('user-default', true, false), ('project-default', false, true)`,
	} {
		if _, err := pool.Exec(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	provisionPolicies(t, pool, singletons.Global)
	gate := rbacstore.NewGate(rbacstore.NewReader(), singletons)
	pools := db.NewPools(pool, nil, nil, "")
	presets, err := rolepresetstore.New(rolepresetstore.Deps{
		Pools: pools, Gate: gate, Audit: audit.New(), Graph: graph.New(), History: history.New(), Positions: writepos.New(), Wakeup: wake{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return env{pool: pool, presets: presets, admin: adminCtx()}
}

func provisionPolicies(t *testing.T, pool *pgxpool.Pool, global entity.RuntimeID) {
	t.Helper()
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	for _, kind := range []struct {
		table string
		of    func(uuid.UUID) entity.RuntimeID
	}{
		{"resource_policies", func(id uuid.UUID) entity.RuntimeID { return entity.NewID[entity.ResourcePolicyKind](id).Runtime() }},
		{"storage_policies", func(id uuid.UUID) entity.RuntimeID { return entity.NewID[entity.StoragePolicyKind](id).Runtime() }},
	} {
		ids := policyIDs(t, tx, `SELECT id FROM `+kind.table)
		for _, id := range ids {
			if err := graph.New().ProvisionIn(t.Context(), tx, kind.of(id), []entity.RuntimeID{global}); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func policyIDs(t *testing.T, tx pgx.Tx, query string) []uuid.UUID {
	t.Helper()
	rows, err := tx.Query(t.Context(), query)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return ids
}

func (e env) domain(t *testing.T) entity.DomainID {
	t.Helper()
	var id uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO domains (name, state) VALUES ($1, 'ready') RETURNING id`, "home-"+suffix()).Scan(&id); err != nil {
		t.Fatal(err)
	}
	d := entity.NewID[entity.DomainKind](id)
	tx, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if err := graph.New().ProvisionGlobal(t.Context(), tx, d.Runtime()); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	return d
}

func (e env) permissions(t *testing.T, roleID uuid.UUID) int {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM permissions WHERE role_id = $1`, roleID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestAPermissionAddedToAPresetReachesTheRolesDerivedFromIt(t *testing.T) {
	e := newEnv(t)
	preset, err := e.presets.Create(e.admin, rolepreset.CreateInput{Name: "viewer-" + suffix(), ScopeType: entity.DomainKind{}.Type()})
	if err != nil {
		t.Fatal(err)
	}
	d := e.domain(t)
	tx, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if err := graph.New().ProvisionPresetRoles(t.Context(), tx, d.Runtime(), graph.RoleTemplate{ScopeName: "home"}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	var derived uuid.UUID
	err = e.pool.QueryRow(t.Context(), `SELECT id FROM roles WHERE role_preset_id = $1 AND scope_id = $2`, preset.ID.UUID(), d.UUID()).Scan(&derived)
	if err != nil {
		t.Fatalf("the role derived from the preset: %v", err)
	}
	before := e.permissions(t, derived)
	res, err := e.presets.AddPermissions(e.admin, preset.ID, []rolepreset.PermissionItem{{EntityType: permission.PermissionTypes()[0], Bit: rbac.PermissionRead}})
	if err != nil || len(res.Failed) != 0 {
		t.Fatalf("add = %+v, %v", res, err)
	}
	if after := e.permissions(t, derived); after != before+1 {
		t.Fatalf("permissions of the derived role = %d, want %d", after, before+1)
	}
}

func adminCtx() context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), Role: rbac.Superadmin}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

func suffix() string {
	s := uuid.Must(uuid.NewV7()).String()
	return s[len(s)-8:]
}
