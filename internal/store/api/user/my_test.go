package userstore_test

import (
	"errors"
	"net/netip"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/user"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// insertUser inserts a ready user of the domain with raw SQL, with its own policies and its
// node in the permission graph below the domain.
func (e env) insertUser(t *testing.T, d entity.DomainID) entity.UserID {
	t.Helper()
	ctx := t.Context()
	policy := "p-" + suffix()
	if _, err := e.pool.Exec(ctx, `INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ($1, 0, 0, 0, 0)`, policy); err != nil {
		t.Fatal(err)
	}
	var id uuid.UUID
	if err := e.pool.QueryRow(ctx, `WITH rp AS (INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id),
		sp AS (INSERT INTO storage_policies (name) VALUES (gen_random_uuid()::text) RETURNING id)
		INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id)
		SELECT 'u-'||gen_random_uuid()::text, gen_random_uuid()::text||'@example.com', $1, 'user', $2, false, rp.id, sp.id FROM rp, sp RETURNING id`, d.UUID(), policy).Scan(&id); err != nil {
		t.Fatal(err)
	}
	uid := entity.NewID[entity.UserKind](id)
	err := pgx.BeginFunc(ctx, e.pool, func(tx pgx.Tx) error {
		return graph.New().ProvisionIn(ctx, tx, uid.Runtime(), []entity.RuntimeID{d.Runtime()})
	})
	if err != nil {
		t.Fatal(err)
	}
	return uid
}

// grantOwnUpdate gives the user a role of its own scope that holds the UPDATE of users.
func (e env) grantOwnUpdate(t *testing.T, id entity.UserID) {
	t.Helper()
	ctx := t.Context()
	var role uuid.UUID
	if err := e.pool.QueryRow(ctx, `INSERT INTO roles (name, source, state, scope_type, scope_id)
		VALUES ('owner-'||gen_random_uuid()::text, 'custom', 'ready', 'user', $1) RETURNING id`, id.UUID()).Scan(&role); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, $2, $3, true)`,
		role, string(user.Type()), int16(rbac.PermissionUpdate)); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, id.UUID(), role); err != nil {
		t.Fatal(err)
	}
}

func TestUpdateMyChangesTheFullNameWithTheUpdateOfTheUserItself(t *testing.T) {
	e := newEnv(t)
	id := e.insertUser(t, newDomain(t, e.pool))
	e.grantOwnUpdate(t, id)
	got, err := e.store.UpdateMy(actorCtx(id, rbac.User), user.MyUpdateInput{FullName: patch.Set("Kim")})
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != id || got.FullName == nil || *got.FullName != "Kim" {
		t.Fatalf("got %v, want the acting user with the full name Kim", got)
	}
}

func TestUpdateMyWithoutTheUpdateOfTheUserIsForbidden(t *testing.T) {
	e := newEnv(t)
	id := e.insertUser(t, newDomain(t, e.pool))
	_, err := e.store.UpdateMy(actorCtx(id, rbac.User), user.MyUpdateInput{FullName: patch.Set("Kim")})
	if !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("err = %v, want forbidden", err)
	}
}

func TestUpdateMyChecksTheClientIPOfTheRequestUnlessForced(t *testing.T) {
	e := newEnv(t)
	id := e.insertUser(t, newDomain(t, e.pool))
	e.grantOwnUpdate(t, id)
	ctx := actorCtx(id, rbac.User)
	other := patch.Set([]netip.Prefix{netip.MustParsePrefix("198.51.100.0/24")})
	if _, err := e.store.UpdateMy(ctx, user.MyUpdateInput{AllowedClientIPs: other}); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("err = %v, want InvalidInput", err)
	}
	own := patch.Set([]netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")})
	if _, err := e.store.UpdateMy(ctx, user.MyUpdateInput{AllowedClientIPs: own}); err != nil {
		t.Fatalf("a list with the address of the request: %v", err)
	}
	if _, err := e.store.UpdateMy(ctx, user.MyUpdateInput{AllowedClientIPs: other, Force: true}); err != nil {
		t.Fatalf("a forced list: %v", err)
	}
}

func TestScopedSearchByDomainReturnsTheUsersOfTheDomain(t *testing.T) {
	e := newEnv(t)
	d := newDomain(t, e.pool)
	e.insertUser(t, d)
	e.insertUser(t, d)
	e.insertUser(t, newDomain(t, e.pool))
	res, err := e.store.ScopedSearch(e.admin, []user.Scope{user.DomainScope(d)}, user.SearchInput{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 2 {
		t.Fatalf("total = %d, want 2", res.Total)
	}
}

// A user on a project holds the capped own row of the share the join writes, and the search by
// the project finds the user through it.
func TestScopedSearchByProjectFindsAJoinedUser(t *testing.T) {
	e := newEnv(t)
	d := newDomain(t, e.pool)
	uid := e.insertUser(t, d)
	e.insertUser(t, d)
	legacy := "pp" + suffix()
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ($1, 0, 0, 0)`, legacy); err != nil {
		t.Fatal(err)
	}
	var id uuid.UUID
	err := e.pool.QueryRow(t.Context(), `INSERT INTO projects (domain_id, name, type, state, total_resource_slots, allowed_vfolder_hosts, resource_policy)
		VALUES ($1, 'p-'||$2::text, 'general', 'ready', '{}', '{}', $3) RETURNING id`, d.UUID(), suffix(), legacy).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	pid := entity.NewID[entity.ProjectKind](id)
	err = pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error {
		if err := graph.New().ProvisionIn(t.Context(), tx, pid.Runtime(), []entity.RuntimeID{d.Runtime()}); err != nil {
			return err
		}
		return graph.New().ResetShare(t.Context(), tx, graph.Link{Scope: pid.Runtime(), Entity: uid.Runtime()}, rbac.PermissionRead)
	})
	if err != nil {
		t.Fatal(err)
	}
	res, err := e.store.ScopedSearch(e.admin, []user.Scope{user.ProjectScope(pid)}, user.SearchInput{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 1 || res.Items[0].ID != uid {
		t.Fatalf("scoped search by the project = %+v, want the joined user", res.Items)
	}
}
