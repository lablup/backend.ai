package permissionstore_test

import (
	"context"
	"errors"
	"net/netip"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/permission"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	permissionstore "github.com/lablup/backend.ai/internal/store/api/permission"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// scopes is a domain with a project and a user, each a graph node and a `virtual_entities` row.
type scopes struct {
	pool    *pgxpool.Pool
	global  entity.RuntimeID
	domain  entity.DomainID
	project entity.ProjectID
	user    entity.UserID
}

func newScopes(t *testing.T) scopes {
	t.Helper()
	pool := dbtest.New(t)
	ctx := t.Context()
	for _, q := range []string{
		`UPDATE resource_policies SET is_user_default = false, is_project_default = false`,
		`UPDATE storage_policies SET is_user_default = false, is_project_default = false`,
		`INSERT INTO resource_policies (name, is_user_default, is_project_default, default_for_unspecified) VALUES ('user-default', true, false, 'UNLIMITED')`,
		`INSERT INTO storage_policies (name, is_user_default, is_project_default) VALUES ('user-default', true, false)`,
	} {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	singletons, err := rbacstore.LoadSingletons(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	var domain uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO domains (name, state) VALUES ($1, 'ready') RETURNING id`, "home-"+suffix()).Scan(&domain); err != nil {
		t.Fatal(err)
	}
	name := "u" + suffix()
	if _, err := pool.Exec(ctx, `INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ($1::text, 0, 0, 0, 0)`, name); err != nil {
		t.Fatal(err)
	}
	var user uuid.UUID
	err = pool.QueryRow(ctx, `INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id, state)
		SELECT $1::text, $1::text||'@example.com', $2, 'user', $1::text, false, rp.id, sp.id, 'ready'
		FROM (SELECT id FROM resource_policies LIMIT 1) rp, (SELECT id FROM storage_policies LIMIT 1) sp RETURNING id`, name, domain).Scan(&user)
	if err != nil {
		t.Fatal(err)
	}
	s := scopes{
		pool: pool, global: singletons.Global,
		domain:  entity.NewID[entity.DomainKind](domain),
		project: entity.NewID[entity.ProjectKind](uuid.Must(uuid.NewV7())),
		user:    entity.NewID[entity.UserKind](user),
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := graph.New().ProvisionGlobal(ctx, tx, s.domain.Runtime()); err != nil {
		t.Fatal(err)
	}
	if err := graph.New().ProvisionIn(ctx, tx, s.project.Runtime(), []entity.RuntimeID{s.domain.Runtime()}); err != nil {
		t.Fatal(err)
	}
	if err := graph.New().ProvisionGlobal(ctx, tx, s.user.Runtime()); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	return s
}

// role makes a ready role owned by the scope, as a graph node under the global singleton.
func (s scopes) role(t *testing.T, scope entity.RuntimeID) entity.RoleID {
	t.Helper()
	var id uuid.UUID
	if err := s.pool.QueryRow(t.Context(), `INSERT INTO roles (name, source, state, scope_type, scope_id) VALUES ($1, 'custom', 'ready', $2, $3) RETURNING id`,
		"r-"+suffix(), string(scope.Type), scope.UUID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	r := entity.NewID[entity.RoleKind](id)
	tx, err := s.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if err := graph.New().ProvisionIn(t.Context(), tx, r.Runtime(), []entity.RuntimeID{s.global}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	return r
}

func (s scopes) grantScopeAdmin(t *testing.T, role entity.RoleID, assignTo uuid.UUID) {
	t.Helper()
	if _, err := s.pool.Exec(t.Context(), `INSERT INTO permissions (role_id, entity_type, permission) VALUES ($1, 'scope_admin', $2)`, role.UUID(), int16(rbac.PermissionUpdate)); err != nil {
		t.Fatal(err)
	}
	if assignTo != uuid.Nil {
		if _, err := s.pool.Exec(t.Context(), `INSERT INTO role_user_relations (role_id, user_id) VALUES ($1, $2)`, role.UUID(), assignTo); err != nil {
			t.Fatal(err)
		}
	}
}

func (s scopes) held(t *testing.T, actor requestctx.ActorUser, asks ...permission.HeldQuery) []permission.Held {
	t.Helper()
	got, err := permissionstore.HeldOf(t.Context(), newStore(t, s.pool), s.pool, permissionstore.HeldAs{Actor: actor, Queries: asks})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func adminContext() context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), Role: rbac.Superadmin}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

func askScopeAdmin(scope entity.RuntimeID) permission.HeldQuery {
	return permission.HeldQuery{ScopeType: scope.Type, ScopeID: scope.UUID, EntityType: permission.ScopeAdmin}
}

func TestScopeAdminIsRejectedForARoleOfAUserScope(t *testing.T) {
	s := newScopes(t)
	store := newStore(t, s.pool)
	role := s.role(t, s.user.Runtime())
	items := []permission.Item{{EntityType: permission.ScopeAdmin, Bit: rbac.PermissionUpdate}}
	if _, err := store.Add(adminContext(), permission.AddInput{RoleID: role, Items: items}); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("add: %v, want invalid input", err)
	}
	if _, err := store.Replace(adminContext(), permission.ReplaceInput{RoleID: role, Items: items}); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("replace: %v, want invalid input", err)
	}
	// A role of a domain takes it.
	domainRole := s.role(t, s.domain.Runtime())
	if res, err := store.Add(adminContext(), permission.AddInput{RoleID: domainRole, Items: items}); err != nil || len(res.Successes) != 1 {
		t.Fatalf("add to a domain role = %+v, %v", res, err)
	}
}

func TestAProjectRoleWithScopeAdminGivesUpdateInThatProject(t *testing.T) {
	s := newScopes(t)
	role := s.role(t, s.project.Runtime())
	s.grantScopeAdmin(t, role, s.user.UUID())
	actor := requestctx.ActorUser{ID: s.user, Role: rbac.User}
	got := s.held(t, actor, askScopeAdmin(s.project.Runtime()), askScopeAdmin(s.domain.Runtime()))
	if len(got[0].Bits) != 1 || got[0].Bits[0] != rbac.PermissionUpdate {
		t.Errorf("project scope_admin = %v, want UPDATE", got[0].Bits)
	}
	if len(got[1].Bits) != 0 {
		t.Errorf("domain scope_admin = %v, want none: the project role is not the administrator of the domain above", got[1].Bits)
	}
}

func TestASuperadminWithADomainScopeAdminRoleHoldsItInThatDomainOnly(t *testing.T) {
	s := newScopes(t)
	role := s.role(t, s.domain.Runtime())
	s.grantScopeAdmin(t, role, s.user.UUID())
	other := entity.NewID[entity.DomainKind](uuid.Must(uuid.NewV7()))
	actor := requestctx.ActorUser{ID: s.user, Role: rbac.Superadmin}
	got := s.held(t, actor, askScopeAdmin(s.domain.Runtime()), askScopeAdmin(other.Runtime()), askScopeAdmin(s.project.Runtime()))
	if len(got[0].Bits) != 1 || got[0].Bits[0] != rbac.PermissionUpdate {
		t.Errorf("own domain = %v, want UPDATE", got[0].Bits)
	}
	if len(got[1].Bits) != 0 || len(got[2].Bits) != 0 {
		t.Errorf("another domain = %v, the project below = %v, want none", got[1].Bits, got[2].Bits)
	}
}
