package loginfailurestore_test

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/loginfailure"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	loginfailurestore "github.com/lablup/backend.ai/internal/store/api/loginfailure"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

const allowed = 3

func ipA() netip.Addr { return netip.MustParseAddr("192.0.2.1") }

func ipB() netip.Addr { return netip.MustParseAddr("192.0.2.2") }

func newStore(t *testing.T) (*loginfailurestore.Store, *pgxpool.Pool) {
	t.Helper()
	pool := dbtest.New(t)
	s, err := loginfailurestore.New(loginfailurestore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(nil, rbacstore.Singletons{})},
		Policy:   loginfailure.Policy{BlockDuration: time.Hour, AllowedFailCount: allowed},
	})
	if err != nil {
		t.Fatal(err)
	}
	return s, pool
}

func name() string {
	s := uuid.Must(uuid.NewV7()).String()
	return "u" + s[len(s)-8:] + "@example.com"
}

func record(t *testing.T, s *loginfailurestore.Store, k loginfailure.Key, times int) {
	t.Helper()
	for range times {
		if err := s.RecordFailure(t.Context(), k); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTheAllowedCountOfFailuresBlocksTheKey(t *testing.T) {
	s, _ := newStore(t)
	k := loginfailure.CredentialKey("corp", name(), ipA())
	record(t, s, k, allowed-1)
	if err := s.Check(t.Context(), k); err != nil {
		t.Fatalf("check after %d failures = %v, want none", allowed-1, err)
	}
	record(t, s, k, 1)
	if err := s.Check(t.Context(), k); !errors.Is(err, loginfailure.ErrBlocked) {
		t.Fatalf("check after %d failures = %v, want blocked", allowed, err)
	}
}

func TestACredentialKeyIsCountedPerInstanceNameAndAddress(t *testing.T) {
	s, _ := newStore(t)
	n := name()
	k := loginfailure.CredentialKey("corp", n, ipA())
	record(t, s, k, allowed)
	for what, other := range map[string]loginfailure.Key{
		"another instance": loginfailure.CredentialKey("ldap", n, ipA()),
		"another name":     loginfailure.CredentialKey("corp", name(), ipA()),
		"another address":  loginfailure.CredentialKey("corp", n, ipB()),
	} {
		if err := s.Check(t.Context(), other); err != nil {
			t.Errorf("check of %s = %v, want none", what, err)
		}
	}
}

func TestTwoSpellingsOfANameCountAsOne(t *testing.T) {
	s, _ := newStore(t)
	record(t, s, loginfailure.CredentialKey("corp", "Alice", ipA()), allowed-1)
	record(t, s, loginfailure.CredentialKey("corp", "\uff41lice", ipA()), 1)
	if err := s.Check(t.Context(), loginfailure.CredentialKey("corp", "ALICE", ipA())); !errors.Is(err, loginfailure.ErrBlocked) {
		t.Fatalf("Check = %v, want blocked: the spellings are one name", err)
	}
}

func TestASecondFactorKeyIsCountedPerUserAndAddress(t *testing.T) {
	s, pool := newStore(t)
	user := insertUser(t, pool)
	k := loginfailure.SecondFactorKey(user, ipA())
	record(t, s, k, allowed)
	if err := s.Check(t.Context(), k); !errors.Is(err, loginfailure.ErrBlocked) {
		t.Fatalf("check after %d failures = %v, want blocked", allowed, err)
	}
	if err := s.Check(t.Context(), loginfailure.SecondFactorKey(user, ipB())); err != nil {
		t.Fatalf("check of another address = %v, want none", err)
	}
	if err := s.Check(t.Context(), loginfailure.SecondFactorKey(insertUser(t, pool), ipA())); err != nil {
		t.Fatalf("check of another user = %v, want none", err)
	}
}

func TestACredentialCountDoesNotBlockTheSecondFactor(t *testing.T) {
	s, pool := newStore(t)
	user := insertUser(t, pool)
	record(t, s, loginfailure.CredentialKey("corp", name(), ipA()), allowed)
	if err := s.Check(t.Context(), loginfailure.SecondFactorKey(user, ipA())); err != nil {
		t.Fatalf("check of a second factor = %v, want none", err)
	}
}

func TestAFailureOfABlockedKeyDoesNotExtendTheBlock(t *testing.T) {
	s, pool := newStore(t)
	n := name()
	k := loginfailure.CredentialKey("corp", n, ipA())
	record(t, s, k, allowed)
	var before time.Time
	if err := pool.QueryRow(t.Context(), `SELECT expires_at FROM login_failures WHERE login_name = $1`, n).Scan(&before); err != nil {
		t.Fatal(err)
	}
	record(t, s, k, 1)
	var after time.Time
	var count int
	if err := pool.QueryRow(t.Context(), `SELECT expires_at, fail_count FROM login_failures WHERE login_name = $1`, n).Scan(&after, &count); err != nil {
		t.Fatal(err)
	}
	if !after.Equal(before) || count != allowed+1 {
		t.Fatalf("expires_at = %v (was %v), count = %d, want the same time and %d", after, before, count, allowed+1)
	}
}

func TestAnExpiredCountIsForgotten(t *testing.T) {
	s, pool := newStore(t)
	n := name()
	if _, err := pool.Exec(t.Context(), `INSERT INTO login_failures (kind, provider_slug, login_name, client_ip, fail_count, expires_at)
VALUES ('credential', 'corp', $1, '192.0.2.1', $2, now() - interval '1 second')`, n, allowed); err != nil {
		t.Fatal(err)
	}
	k := loginfailure.CredentialKey("corp", n, ipA())
	if err := s.Check(t.Context(), k); err != nil {
		t.Fatalf("check of an expired block = %v, want none", err)
	}
	record(t, s, k, 1)
	var count int
	if err := pool.QueryRow(t.Context(), `SELECT fail_count FROM login_failures WHERE login_name = $1`, n).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("count after an expired block = %d, want 1", count)
	}
}

func TestClearEndsTheBlock(t *testing.T) {
	s, pool := newStore(t)
	user := insertUser(t, pool)
	for _, k := range []loginfailure.Key{loginfailure.CredentialKey("corp", name(), ipA()), loginfailure.SecondFactorKey(user, ipA())} {
		record(t, s, k, allowed)
		if err := s.Clear(t.Context(), k); err != nil {
			t.Fatal(err)
		}
		if err := s.Check(t.Context(), k); err != nil {
			t.Fatalf("check of %s after clear = %v, want none", k.Kind, err)
		}
	}
}

func TestAnIncompleteKeyIsRejected(t *testing.T) {
	s, _ := newStore(t)
	for what, k := range map[string]loginfailure.Key{
		"no address":      loginfailure.CredentialKey("corp", "a", netip.Addr{}),
		"no slug":         loginfailure.CredentialKey("", "a", ipA()),
		"no name":         loginfailure.CredentialKey("corp", "", ipA()),
		"no user":         loginfailure.SecondFactorKey(entity.UserID{}, ipA()),
		"no kind":         {ClientIP: ipA()},
		"a second factor": {Kind: loginfailure.KindSecondFactor, ClientIP: ipA()},
	} {
		if err := s.RecordFailure(t.Context(), k); err == nil {
			t.Errorf("%s: want an error", what)
		}
	}
}

func TestPolicyValidation(t *testing.T) {
	deps := loginfailurestore.Deps{Pipeline: pipeline.Env{Pools: db.NewPools(nil, nil, nil, ""), Gate: rbacstore.NewGate(nil, rbacstore.Singletons{})}}
	for name, p := range map[string]loginfailure.Policy{
		"short block": {BlockDuration: time.Millisecond, AllowedFailCount: 1},
		"no count":    {BlockDuration: time.Minute, AllowedFailCount: -1},
	} {
		deps.Policy = p
		want := p.Validate()
		if _, err := loginfailurestore.New(deps); err == nil || want == nil || err.Error() != want.Error() {
			t.Errorf("%s: New = %v, want the error of the policy %v", name, err, want)
		}
	}
}

// insertUser inserts a user with its domain and policies.
func insertUser(t *testing.T, pool *pgxpool.Pool) entity.UserID {
	t.Helper()
	ctx := t.Context()
	n := name()
	var domainID uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO domains (name, state) VALUES ('d-'||$1::text, 'ready') RETURNING id`, n).Scan(&domainID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ('p-'||$1::text, 0, 0, 0, 0)`, n); err != nil {
		t.Fatal(err)
	}
	var id uuid.UUID
	err := pool.QueryRow(ctx, `WITH rp AS (INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id),
		sp AS (INSERT INTO storage_policies (name) VALUES (gen_random_uuid()::text) RETURNING id)
		INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id)
		SELECT $1::text, $1::text, $2, 'user', 'p-'||$1::text, false, rp.id, sp.id FROM rp, sp RETURNING id`, n, domainID).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.UserKind](id)
}

// newGatedStore is newStore with the gate of the permission graph, which CheckOwn reads.
func newGatedStore(t *testing.T) (*loginfailurestore.Store, *pgxpool.Pool) {
	t.Helper()
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	s, err := loginfailurestore.New(loginfailurestore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons)},
		Policy:   loginfailure.Policy{BlockDuration: time.Hour, AllowedFailCount: allowed},
	})
	if err != nil {
		t.Fatal(err)
	}
	return s, pool
}

func actorCtx(t *testing.T, id entity.UserID, role rbac.SystemRole) context.Context {
	t.Helper()
	u := requestctx.ActorUser{ID: id, Role: role}
	ctx := requestctx.WithRequestID(t.Context(), "request-login-failure")
	ctx = requestctx.WithClientIP(ctx, ipA())
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

// grantSelf adds the permission graph node of the user, which owns and governs itself, with a role
// of its own scope that holds the permission of the user type.
func grantSelf(t *testing.T, pool *pgxpool.Pool, user entity.UserID, permission rbac.Permission) {
	t.Helper()
	run := func(sql string, args ...any) {
		if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	userType := string(entity.UserKind{}.Type())
	var node, role uuid.UUID
	if err := pool.QueryRow(t.Context(), `INSERT INTO virtual_entities (entity_type, entity_id) VALUES ($1, $2) RETURNING id`, userType, user.UUID()).Scan(&node); err != nil {
		t.Fatal(err)
	}
	run(`INSERT INTO entity_memberships (virtual_entity_id, member_entity_id, capped) VALUES ($1, $1, false)`, node)
	run(`INSERT INTO scope_bindings (virtual_entity_id, scope_entity_id, permission_cap) VALUES ($1, $1, NULL)`, node)
	if err := pool.QueryRow(t.Context(), `INSERT INTO roles (name, source, state, scope_type, scope_id) VALUES ($1, 'custom', 'ready', $2, $3) RETURNING id`,
		"role-"+name(), userType, user.UUID()).Scan(&role); err != nil {
		t.Fatal(err)
	}
	run(`INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, $2, $3, true)`, role, userType, int16(permission))
	run(`INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, user.UUID(), role)
}

func wantForbidden(t *testing.T, what string, err error) {
	t.Helper()
	if k, ok := errcode.KindOf(err); !ok || k != errcode.Forbidden {
		t.Errorf("%s: %v, want Forbidden", what, err)
	}
}

func TestAUserChecksItsOwnBlockAndASuperadminAnyBlock(t *testing.T) {
	s, pool := newGatedStore(t)
	user, admin := insertUser(t, pool), insertUser(t, pool)
	grantSelf(t, pool, user, rbac.PermissionRead)
	k := loginfailure.SecondFactorKey(user, ipA())
	record(t, s, k, allowed-1)
	if err := s.CheckOwn(actorCtx(t, user, rbac.User), k); err != nil {
		t.Fatalf("check under the limit = %v, want none", err)
	}
	record(t, s, k, 1)
	for what, ctx := range map[string]context.Context{
		"the user": actorCtx(t, user, rbac.User), "a superadmin": actorCtx(t, admin, rbac.Superadmin),
	} {
		if err := s.CheckOwn(ctx, k); !errors.Is(err, loginfailure.ErrBlocked) {
			t.Errorf("check by %s = %v, want blocked", what, err)
		}
	}
}

func TestAUserAndAMonitorDoNotCheckTheBlockOfAnotherUser(t *testing.T) {
	s, pool := newGatedStore(t)
	owner, other := insertUser(t, pool), insertUser(t, pool)
	grantSelf(t, pool, other, rbac.PermissionRead)
	k := loginfailure.SecondFactorKey(owner, ipA())
	record(t, s, k, allowed)
	wantForbidden(t, "user", s.CheckOwn(actorCtx(t, other, rbac.User), k))
	wantForbidden(t, "monitor", s.CheckOwn(actorCtx(t, other, rbac.Monitor), k))
}

func TestAUserWithoutTheReadOfItselfDoesNotCheckItsBlock(t *testing.T) {
	s, pool := newGatedStore(t)
	user := insertUser(t, pool)
	grantSelf(t, pool, user, rbac.PermissionUpdate)
	wantForbidden(t, "without the READ", s.CheckOwn(actorCtx(t, user, rbac.User), loginfailure.SecondFactorKey(user, ipA())))
}

func TestNewRequiresTheValuesOfTheEnv(t *testing.T) {
	full := pipeline.Env{
		Pools: db.NewPools(nil, nil, nil, ""),
		Gate:  rbacstore.NewGate(rbacstore.NewReader(), rbacstore.Singletons{}),
	}
	for name, drop := range map[string]func(*pipeline.Env){
		"Pools": func(e *pipeline.Env) { e.Pools = nil },
		"Gate":  func(e *pipeline.Env) { e.Gate = nil },
	} {
		env := full
		drop(&env)
		if _, err := loginfailurestore.New(loginfailurestore.Deps{Pipeline: env}); err == nil || !strings.Contains(err.Error(), name+" is required") {
			t.Errorf("no %s: New = %v, want the error that it is required", name, err)
		}
	}
	if _, err := loginfailurestore.New(loginfailurestore.Deps{Pipeline: full}); err != nil {
		t.Errorf("complete env: %v", err)
	}
}
