package loginstore_test

import (
	"context"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/login"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	loginstore "github.com/lablup/backend.ai/internal/store/api/login"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

const rfcKey = "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"

// newTOTPStore is newStore with the singletons of the permission graph, which the gate of a
// self-service write reads.
func newTOTPStore(t *testing.T) (*loginstore.Store, *pgxpool.Pool) {
	t.Helper()
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	carry, totpKey := columns(t)
	s, err := loginstore.New(loginstore.Deps{
		Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons),
		Audit: audit.New(), Positions: writepos.New(), Carry: carry, TOTPKey: totpKey,
	})
	if err != nil {
		t.Fatal(err)
	}
	return s, pool
}

func actorCtx(id entity.UserID, role rbac.SystemRole) context.Context {
	u := requestctx.ActorUser{ID: id, Role: role}
	ctx := requestctx.WithRequestID(context.Background(), "request-totp")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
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

// grantUpdate gives the user a role of its own scope that holds the UPDATE of the user type.
func grantUpdate(t *testing.T, pool *pgxpool.Pool, user entity.UserID) {
	t.Helper()
	var role uuid.UUID
	err := pool.QueryRow(t.Context(), `INSERT INTO roles (name, source, state, scope_type, scope_id) VALUES ($1, 'custom', 'ready', $2, $3) RETURNING id`,
		"role-"+uuid.Must(uuid.NewV7()).String(), string(user.Runtime().Type), user.UUID()).Scan(&role)
	if err != nil {
		t.Fatal(err)
	}
	exec(t, pool, `INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, $2, $3, true)`,
		role, string(entity.UserKind{}.Type()), int16(rbac.PermissionUpdate))
	exec(t, pool, `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, user.UUID(), role)
}

type totpRow struct {
	Key       *string
	Activated bool
	Step      *int64
}

func readTOTP(t *testing.T, pool *pgxpool.Pool, user entity.UserID) totpRow {
	t.Helper()
	var r totpRow
	err := pool.QueryRow(t.Context(), `SELECT totp_key, totp_activated, totp_last_step FROM users WHERE id = $1`, user.UUID()).Scan(&r.Key, &r.Activated, &r.Step)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func codeOf(t *testing.T, key string, at time.Time) string {
	t.Helper()
	c, ok := login.TOTPCode(key, at)
	if !ok {
		t.Fatal("the key is not base32")
	}
	return c
}

func auditCount(t *testing.T, pool *pgxpool.Pool, action string) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM audit_logs WHERE action_name = $1 AND status = 'success'`, action).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestAChallengeKeepsItsCarryEncryptedAndGivesItBack(t *testing.T) {
	s, pool := newStore(t)
	user := insertUser(t, pool, unique(), nil)
	inst := provider(t, s)
	token, start := secret(t), secret(t)
	now := time.Now()
	err := s.IssueChallenge(requestCtx(t), login.NewChallenge{
		TokenHash: token, StartCookieHash: start, ProviderID: inst.ID, UserID: user,
		Status: login.StatusSecondFactorSetup, Carry: rfcKey, CreatedAt: now, ExpiresAt: now.Add(time.Minute),
	})
	if err != nil {
		t.Fatal(err)
	}
	var stored string
	if err := pool.QueryRow(t.Context(), `SELECT carry FROM login_challenges WHERE token_hash = $1`, token).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(stored, "bai-enc:") || strings.Contains(stored, rfcKey) {
		t.Fatalf("the stored carry is %q, want the encrypted form", stored)
	}
	ref := login.ChallengeRef{TokenHash: token, StartCookieHash: start}
	c, ok, err := s.PeekChallenge(t.Context(), ref, now)
	if err != nil || !ok || c.Carry != rfcKey || c.Status != login.StatusSecondFactorSetup {
		t.Fatalf("peek = %+v, %v, %v; want the carry back", c, ok, err)
	}
	next := secret(t)
	c, ok, err = s.ReissueChallenge(requestCtx(t), login.Reissue{StartCookieHash: start, NewTokenHash: next, ExpiresAt: now.Add(time.Hour)}, now)
	if err != nil || !ok || c.Carry != rfcKey {
		t.Fatalf("reissue = %+v, %v, %v; want the carry back", c, ok, err)
	}
	if _, ok, err := s.ConsumeChallenge(requestCtx(t), login.ChallengeRef{TokenHash: next, StartCookieHash: start}, now); err != nil || !ok {
		t.Fatalf("consume = %v, %v", ok, err)
	}
}

func TestAChallengeWithNoCarryHasNone(t *testing.T) {
	s, pool := newStore(t)
	user := insertUser(t, pool, unique(), nil)
	token, start := secret(t), secret(t)
	now := time.Now()
	err := s.IssueChallenge(requestCtx(t), login.NewChallenge{
		TokenHash: token, StartCookieHash: start, ProviderID: provider(t, s).ID, UserID: user,
		Status: login.StatusSecondFactorRequired, CreatedAt: now, ExpiresAt: now.Add(time.Minute),
	})
	if err != nil {
		t.Fatal(err)
	}
	c, ok, err := s.PeekChallenge(t.Context(), login.ChallengeRef{TokenHash: token, StartCookieHash: start}, now)
	if err != nil || !ok || c.Carry != "" {
		t.Fatalf("peek = %+v, %v, %v", c, ok, err)
	}
}

func TestALoginEnrollsTheKeyOnTheCodeOfItAndChecksItAfter(t *testing.T) {
	s, pool := newStore(t)
	user := insertUser(t, pool, unique(), nil)
	ctx := requestCtx(t)
	now := time.Now()
	enroll := login.TOTPVerification{User: user, Mode: login.TOTPEnroll, Key: rfcKey, Code: codeOf(t, rfcKey, now), Now: now}

	wrong := enroll
	wrong.Code = "00000a"
	if v, err := s.VerifyLoginTOTP(ctx, wrong); err != nil || v != login.TOTPWrongCode {
		t.Fatalf("a wrong code: %v, %v", v, err)
	}
	if r := readTOTP(t, pool, user); r.Key != nil || r.Activated {
		t.Fatalf("a wrong code wrote the key: %+v", r)
	}
	if v, err := s.VerifyLoginTOTP(ctx, enroll); err != nil || v != login.TOTPAccepted {
		t.Fatalf("enroll: %v, %v", v, err)
	}
	r := readTOTP(t, pool, user)
	if !r.Activated || r.Key == nil || !strings.HasPrefix(*r.Key, "bai-enc:") || strings.Contains(*r.Key, rfcKey) || r.Step == nil || *r.Step != login.TOTPStepAt(now) {
		t.Fatalf("the enrolled key: %+v", r)
	}
	if n := auditCount(t, pool, "activate_user_totp"); n != 1 {
		t.Errorf("activate_user_totp audit entries = %d, want 1", n)
	}
	facts, _, err := s.UserByID(t.Context(), user)
	if err != nil || !facts.TOTPActivated {
		t.Fatalf("facts = %+v, %v", facts, err)
	}
	if v, err := s.VerifyLoginTOTP(ctx, enroll); err != nil || v != login.TOTPWrongState {
		t.Errorf("enroll of a user that enrolled: %v, %v", v, err)
	}

	check := login.TOTPVerification{User: user, Mode: login.TOTPCheck, Code: enroll.Code, Now: now}
	if v, err := s.VerifyLoginTOTP(ctx, check); err != nil || v != login.TOTPWrongCode {
		t.Errorf("the code of the step the key was enrolled with: %v, %v", v, err)
	}
	later := now.Add(login.TOTPPeriod)
	check.Code, check.Now = codeOf(t, rfcKey, later), later
	if v, err := s.VerifyLoginTOTP(ctx, check); err != nil || v != login.TOTPAccepted {
		t.Fatalf("check: %v, %v", v, err)
	}
	if r := readTOTP(t, pool, user); r.Step == nil || *r.Step != login.TOTPStepAt(later) {
		t.Errorf("the step was not recorded: %+v", r)
	}
	if v, err := s.VerifyLoginTOTP(ctx, check); err != nil || v != login.TOTPWrongCode {
		t.Errorf("the code of a step used: %v, %v", v, err)
	}
	if n := auditCount(t, pool, "activate_user_totp"); n != 1 {
		t.Errorf("a check wrote an audit entry: %d", n)
	}
}

func TestACheckOfAUserWithNoKeyIsWrongState(t *testing.T) {
	s, pool := newStore(t)
	user := insertUser(t, pool, unique(), nil)
	now := time.Now()
	v, err := s.VerifyLoginTOTP(requestCtx(t), login.TOTPVerification{User: user, Mode: login.TOTPCheck, Code: codeOf(t, rfcKey, now), Now: now})
	if err != nil || v != login.TOTPWrongState {
		t.Fatalf("verdict = %v, %v", v, err)
	}
	gone := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	v, err = s.VerifyLoginTOTP(requestCtx(t), login.TOTPVerification{User: gone, Mode: login.TOTPCheck, Code: codeOf(t, rfcKey, now), Now: now})
	if err != nil || v != login.TOTPWrongState {
		t.Fatalf("a user that is gone: %v, %v", v, err)
	}
	if _, err := s.VerifyLoginTOTP(requestCtx(t), login.TOTPVerification{User: user, Mode: login.TOTPDisable, Now: now}); err == nil {
		t.Error("a self-service mode was run as a login")
	}
}

func TestTheActingUserBeginsActivatesAndDisablesItsKey(t *testing.T) {
	s, pool := newTOTPStore(t)
	user := insertUser(t, pool, unique(), nil)
	addNode(t, pool, user)
	grantUpdate(t, pool, user)
	ctx := actorCtx(user, rbac.User)
	now := time.Now()

	if v, err := s.BeginTOTP(ctx, user, rfcKey); err != nil || v != login.TOTPAccepted {
		t.Fatalf("begin: %v, %v", v, err)
	}
	if r := readTOTP(t, pool, user); r.Key == nil || r.Activated || !strings.HasPrefix(*r.Key, "bai-enc:") {
		t.Fatalf("the begun key: %+v", r)
	}
	if v, err := s.BeginTOTP(ctx, user, "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP"); err != nil || v != login.TOTPAccepted {
		t.Fatalf("a key that was begun is replaced: %v, %v", v, err)
	}
	if v, err := s.BeginTOTP(ctx, user, rfcKey); err != nil || v != login.TOTPAccepted {
		t.Fatalf("begin again: %v, %v", v, err)
	}
	activate := login.TOTPVerification{User: user, Mode: login.TOTPActivate, Code: "000000", Now: now}
	if v, err := s.ChangeTOTP(ctx, activate); err != nil || v != login.TOTPWrongCode {
		t.Fatalf("activate with a wrong code: %v, %v", v, err)
	}
	if r := readTOTP(t, pool, user); r.Activated {
		t.Fatalf("a wrong code activated the key: %+v", r)
	}
	activate.Code = codeOf(t, rfcKey, now)
	if v, err := s.ChangeTOTP(ctx, activate); err != nil || v != login.TOTPAccepted {
		t.Fatalf("activate: %v, %v", v, err)
	}
	if r := readTOTP(t, pool, user); !r.Activated || r.Step == nil || *r.Step != login.TOTPStepAt(now) {
		t.Fatalf("the activated key: %+v", r)
	}
	if v, err := s.ChangeTOTP(ctx, activate); err != nil || v != login.TOTPWrongState {
		t.Errorf("activate twice: %v, %v", v, err)
	}
	if v, err := s.BeginTOTP(ctx, user, rfcKey); err != nil || v != login.TOTPWrongState {
		t.Errorf("begin after the activation: %v, %v", v, err)
	}

	disable := login.TOTPVerification{User: user, Mode: login.TOTPDisable, Code: codeOf(t, rfcKey, now), Now: now}
	if v, err := s.ChangeTOTP(ctx, disable); err != nil || v != login.TOTPWrongCode {
		t.Errorf("disable with the code of a step used: %v, %v", v, err)
	}
	later := now.Add(login.TOTPPeriod)
	disable.Code, disable.Now = codeOf(t, rfcKey, later), later
	if v, err := s.ChangeTOTP(ctx, disable); err != nil || v != login.TOTPAccepted {
		t.Fatalf("disable: %v, %v", v, err)
	}
	if r := readTOTP(t, pool, user); r.Key != nil || r.Activated || r.Step != nil {
		t.Fatalf("the removed key: %+v", r)
	}
	if v, err := s.ChangeTOTP(ctx, disable); err != nil || v != login.TOTPWrongState {
		t.Errorf("disable with no key: %v, %v", v, err)
	}
	for _, action := range []string{"create_user_totp", "activate_user_totp", "purge_user_totp"} {
		if n := auditCount(t, pool, action); n == 0 {
			t.Errorf("no audit entry of %s", action)
		}
	}
}

func TestAnotherUserDoesNotChangeTheKey(t *testing.T) {
	s, pool := newTOTPStore(t)
	owner := insertUser(t, pool, unique(), nil)
	other := insertUser(t, pool, unique(), nil)
	addNode(t, pool, owner)
	addNode(t, pool, other)
	grantUpdate(t, pool, owner)
	ctx := actorCtx(other, rbac.User)
	now := time.Now()
	if _, err := s.BeginTOTP(ctx, owner, rfcKey); err == nil {
		t.Error("begin: want a refusal")
	}
	if _, err := s.ChangeTOTP(ctx, login.TOTPVerification{User: owner, Mode: login.TOTPActivate, Code: codeOf(t, rfcKey, now), Now: now}); err == nil {
		t.Error("activate: want a refusal")
	}
	if _, err := s.ChangeTOTP(ctx, login.TOTPVerification{User: owner, Mode: login.TOTPDisable, Code: codeOf(t, rfcKey, now), Now: now}); err == nil {
		t.Error("disable: want a refusal")
	}
	if r := readTOTP(t, pool, owner); r.Key != nil || r.Activated {
		t.Errorf("the key of the owner changed: %+v", r)
	}
}
