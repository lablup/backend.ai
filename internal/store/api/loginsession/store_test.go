package loginsessionstore_test

import (
	"context"
	"errors"
	"net/netip"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/loginsession"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	loginsessionstore "github.com/lablup/backend.ai/internal/store/api/loginsession"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

type dropAudit struct{}

func (dropAudit) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

func exec(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func newStore(t *testing.T, pool *pgxpool.Pool) *loginsessionstore.Store {
	t.Helper()
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	s, err := loginsessionstore.New(loginsessionstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: dropAudit{}, Positions: writepos.New()},
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func actorCtx(id entity.UserID, role rbac.SystemRole) context.Context {
	u := requestctx.ActorUser{ID: id, Role: role}
	ctx := requestctx.WithRequestID(context.Background(), "request-login")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

func insertUser(t *testing.T, pool *pgxpool.Pool, name string) entity.UserID {
	t.Helper()
	ctx := t.Context()
	var domainID uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO domains (name, state) VALUES ('d-'||$1::text, 'ready') RETURNING id`, name).Scan(&domainID); err != nil {
		t.Fatal(err)
	}
	exec(t, pool, `INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ('p-'||$1::text, 0, 0, 0, 0)`, name)
	var id uuid.UUID
	err := pool.QueryRow(ctx, `WITH rp AS (INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id),
		sp AS (INSERT INTO storage_policies (name) VALUES (gen_random_uuid()::text) RETURNING id)
		INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id)
		SELECT $1::text, $1::text||'@example.com', $2, 'user', 'p-'||$1::text, false, rp.id, sp.id FROM rp, sp RETURNING id`, name, domainID).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.UserKind](id)
}

// addNode adds the permission graph node of the user, which owns and governs itself.
func addNode(t *testing.T, pool *pgxpool.Pool, user entity.UserID) {
	t.Helper()
	var node uuid.UUID
	err := pool.QueryRow(t.Context(), `INSERT INTO virtual_entities (entity_type, entity_id) VALUES ($1, $2) RETURNING id`,
		string(entity.UserKind{}.Type()), user.UUID()).Scan(&node)
	if err != nil {
		t.Fatal(err)
	}
	exec(t, pool, `INSERT INTO entity_memberships (virtual_entity_id, member_entity_id, capped) VALUES ($1, $1, false)`, node)
	exec(t, pool, `INSERT INTO scope_bindings (virtual_entity_id, scope_entity_id, permission_cap) VALUES ($1, $1, NULL)`, node)
}

// grantSelf gives the user a role of its own scope that holds the permission on the user type.
func grantSelf(t *testing.T, pool *pgxpool.Pool, user entity.UserID, p rbac.Permission) {
	t.Helper()
	var role uuid.UUID
	err := pool.QueryRow(t.Context(), `INSERT INTO roles (name, source, state, scope_type, scope_id) VALUES ($1, 'custom', 'ready', $2, $3) RETURNING id`,
		"role-"+uuid.Must(uuid.NewV7()).String(), string(user.Runtime().Type), user.UUID()).Scan(&role)
	if err != nil {
		t.Fatal(err)
	}
	exec(t, pool, `INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, $2, $3, true)`,
		role, string(entity.UserKind{}.Type()), int16(p))
	exec(t, pool, `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, user.UUID(), role)
}

func insertSession(t *testing.T, pool *pgxpool.Pool, user entity.UserID, n byte) entity.LoginSessionID {
	t.Helper()
	hash := make([]byte, 32)
	hash[0], hash[1] = n, byte(user.UUID()[0])
	var id uuid.UUID
	err := pool.QueryRow(t.Context(), `INSERT INTO login_sessions (user_id, token_hash, expires_at) VALUES ($1, $2, now() + interval '1 day') RETURNING id`,
		user.UUID(), hash).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return entity.NewFieldID[entity.LoginSessionKind](id)
}

func historyResults(t *testing.T, pool *pgxpool.Pool, user entity.UserID) []string {
	t.Helper()
	rows, err := pool.Query(t.Context(), `SELECT result FROM login_history WHERE user_id = $1 ORDER BY created_at, id`, user.UUID())
	if err != nil {
		t.Fatal(err)
	}
	got, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestRevokeEndsTheSessionAndWritesTheHistoryOnce(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	user := insertUser(t, pool, "ls-revoke")
	id := insertSession(t, pool, user, 1)

	got, err := s.Revoke(actorCtx(user, rbac.Superadmin), id)
	if err != nil || got.Status != loginsession.StatusRevoked || got.InvalidatedAt == nil {
		t.Fatalf("Revoke = %+v, %v; want a revoked session with its end time", got, err)
	}
	if h := historyResults(t, pool, user); len(h) != 1 || h[0] != "revoked_by_user" {
		t.Fatalf("history = %v, want one revoked_by_user", h)
	}
	again, err := s.Revoke(actorCtx(user, rbac.Superadmin), id)
	if err != nil || again.Status != loginsession.StatusRevoked {
		t.Fatalf("second Revoke = %+v, %v; want the revoked session as it is", again, err)
	}
	if h := historyResults(t, pool, user); len(h) != 1 {
		t.Fatalf("history after the second revoke = %v, want no new row", h)
	}
}

func TestRevokeByAnotherUserIsRecordedAsAdmin(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	user := insertUser(t, pool, "ls-admin-user")
	admin := insertUser(t, pool, "ls-admin")
	id := insertSession(t, pool, user, 2)
	var domain uuid.UUID
	if err := pool.QueryRow(t.Context(), `SELECT domain_id FROM users WHERE id = $1`, user.UUID()).Scan(&domain); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Revoke(actorCtx(admin, rbac.Superadmin), id); err != nil {
		t.Fatal(err)
	}
	if h := historyResults(t, pool, user); len(h) != 1 || h[0] != "revoked_by_admin" {
		t.Fatalf("history = %v, want one revoked_by_admin", h)
	}
	var got *uuid.UUID
	if err := pool.QueryRow(t.Context(), `SELECT domain_id FROM login_history WHERE user_id = $1`, user.UUID()).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got == nil || *got != domain {
		t.Fatalf("history domain = %v, want the domain of the user %v", got, domain)
	}
}

func TestRevokeUserEndsEveryActiveSession(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	user := insertUser(t, pool, "ls-revoke-all")
	first, second := insertSession(t, pool, user, 3), insertSession(t, pool, user, 4)
	if _, err := s.Revoke(actorCtx(user, rbac.Superadmin), first); err != nil {
		t.Fatal(err)
	}
	got, err := s.RevokeUser(actorCtx(user, rbac.Superadmin), user)
	if err != nil || len(got) != 1 || got[0].ID != second {
		t.Fatalf("RevokeUser = %+v, %v; want only the session that was still active", got, err)
	}
	if h := historyResults(t, pool, user); len(h) != 2 {
		t.Fatalf("history = %v, want one row for each revoke", h)
	}
}

func TestRevokeUserOfAMissingUserIsNotFound(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	admin := insertUser(t, pool, "ls-revoke-missing")
	missing := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	_, err := s.RevokeUser(actorCtx(admin, rbac.Superadmin), missing)
	if kind, _ := errcode.KindOf(err); kind != errcode.NotFound {
		t.Fatalf("RevokeUser of a missing user = %v, want NotFound", err)
	}
}

func TestAnotherUserDoesNotReachTheSessions(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	owner := insertUser(t, pool, "ls-gate-owner")
	other := insertUser(t, pool, "ls-gate-other")
	addNode(t, pool, owner)
	addNode(t, pool, other)
	grantSelf(t, pool, owner, rbac.PermissionRead)
	grantSelf(t, pool, owner, rbac.PermissionUpdate)
	id := insertSession(t, pool, owner, 5)

	t.Run("the owner reads its sessions", func(t *testing.T) {
		res, err := s.MySearch(actorCtx(owner, rbac.User), loginsession.SearchInput{})
		if err != nil || len(res.Items) != 1 || res.Items[0].ID != id {
			t.Fatalf("MySearch = %+v, %v; want the session", res.Items, err)
		}
	})
	t.Run("another user cannot read the sessions", func(t *testing.T) {
		_, err := s.ScopedSearch(actorCtx(other, rbac.User), loginsession.ScopedSearchInput{UserIDs: []entity.UserID{owner}})
		if kind, _ := errcode.KindOf(err); kind == "" {
			t.Fatalf("ScopedSearch = %v, want a refusal", err)
		}
		if _, err := s.GlobalSearch(actorCtx(other, rbac.User), loginsession.SearchInput{}); err == nil {
			t.Fatal("GlobalSearch: want a refusal")
		}
	})
	t.Run("another user cannot revoke the sessions", func(t *testing.T) {
		ctx := actorCtx(other, rbac.User)
		if _, err := s.Revoke(ctx, id); err == nil {
			t.Error("Revoke: want a refusal")
		}
		if _, err := s.RevokeUser(ctx, owner); err == nil {
			t.Error("RevokeUser: want a refusal")
		}
		res, err := s.PartialBulkRevoke(ctx, []entity.LoginSessionID{id})
		if err != nil || len(res.Successes) != 0 || len(res.Failed) != 1 {
			t.Errorf("PartialBulkRevoke = %+v, %v; want the session failed", res, err)
		}
	})
	t.Run("a superadmin reads every session", func(t *testing.T) {
		res, err := s.GlobalSearch(actorCtx(other, rbac.Superadmin), loginsession.SearchInput{})
		if err != nil || len(res.Items) == 0 {
			t.Fatalf("GlobalSearch = %+v, %v; want the sessions", res.Items, err)
		}
	})
}

func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	pool := dbtest.New(t)
	spec, orders := loginsessionstore.SpecOf(newStore(t, pool))
	searchtest.CheckOrderIndexes(t, pool, spec, orders)
}

func TestSessionsAreNotReadOnBehalfOfAnotherUser(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	owner := insertUser(t, pool, "ls-acting")
	insertSession(t, pool, owner, 7)
	admin := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), Role: rbac.Superadmin}
	as := requestctx.ActorUser{ID: owner, Role: rbac.User}
	ctx := requestctx.WithActor(actorCtx(owner, rbac.User), requestctx.UserActor(admin, as))
	if _, err := s.ScopedSearch(ctx, loginsession.ScopedSearchInput{UserIDs: []entity.UserID{owner}}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("ScopedSearch as another user = %v, want Forbidden", err)
	}
	if _, err := s.GlobalSearch(ctx, loginsession.SearchInput{}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("GlobalSearch as another user = %v, want Forbidden", err)
	}
}

func TestRevokeAsAnotherUserIsRecordedAsTheAdmin(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	owner := insertUser(t, pool, "ls-acting-revoke")
	id := insertSession(t, pool, owner, 8)
	admin := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), Role: rbac.Superadmin}
	ctx := requestctx.WithActor(actorCtx(owner, rbac.Superadmin), requestctx.UserActor(admin, requestctx.ActorUser{ID: owner, Role: rbac.Superadmin}))
	if _, err := s.Revoke(ctx, id); err != nil {
		t.Fatal(err)
	}
	if got := historyResults(t, pool, owner); len(got) != 1 || got[0] != "revoked_by_admin" {
		t.Fatalf("history = %v, want revoked_by_admin", got)
	}
}

// The history row of a revoke stores the address of the request as the client IP masking policy of
// the login history, else the default policy, makes of it.
func TestRevokeMasksTheClientAddressOfTheHistory(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	user := insertUser(t, pool, "ls-mask")
	addressOf := func() *string {
		var v *string
		if err := pool.QueryRow(t.Context(), `SELECT host(client_ip) FROM login_history WHERE user_id = $1 ORDER BY created_at DESC, id LIMIT 1`, user.UUID()).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	revoke := func(n byte) {
		if _, err := s.Revoke(actorCtx(user, rbac.Superadmin), insertSession(t, pool, user, n)); err != nil {
			t.Fatal(err)
		}
	}
	revoke(3)
	if got := addressOf(); got == nil || *got != "192.0.2.1" {
		t.Fatalf("without a policy = %v, want the address", got)
	}
	exec(t, pool, `INSERT INTO client_ip_masking_policies (target_type, mode) VALUES ('default', 'truncate')`)
	revoke(4)
	if got := addressOf(); got == nil || *got != "192.0.2.0" {
		t.Fatalf("default truncate = %v, want 192.0.2.0", got)
	}
	exec(t, pool, `INSERT INTO client_ip_masking_policies (target_type, mode) VALUES ('login_history', 'drop')`)
	revoke(5)
	if got := addressOf(); got != nil {
		t.Fatalf("login_history drop = %v, want none", *got)
	}
}
