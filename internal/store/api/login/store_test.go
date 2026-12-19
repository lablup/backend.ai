package loginstore_test

import (
	"context"
	"crypto/rand"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/login"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	secretpool "github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	loginstore "github.com/lablup/backend.ai/internal/store/api/login"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
)

// testKey is a key encryption key of the config provider.
const testKey = "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="

// providerSecretColumn makes the encrypted column of the secret of an instance.
func providerSecretColumn(t *testing.T) *secretcol.Column {
	t.Helper()
	cp, err := secretpool.NewConfigProvider(secretpool.ConfigProviderOptions{ActiveKeyID: "v1", Keys: map[string]string{"v1": testKey}})
	if err != nil {
		t.Fatal(err)
	}
	sp, err := secretpool.NewPool([]secretpool.KeyProvider{cp}, secretpool.ProviderConfig)
	if err != nil {
		t.Fatal(err)
	}
	col, err := secretcol.New(sp, schema.AuthProvidersSecret)
	if err != nil {
		t.Fatal(err)
	}
	return col
}

// columns builds the encrypted columns of the store: the carry of a challenge, tied to its row,
// and the key of a user.
func columns(t *testing.T) (carry, totpKey *secretcol.Column) {
	t.Helper()
	cp, err := secretpool.NewConfigProvider(secretpool.ConfigProviderOptions{ActiveKeyID: "v1", Keys: map[string]string{"v1": testKey}})
	if err != nil {
		t.Fatal(err)
	}
	sp, err := secretpool.NewPool([]secretpool.KeyProvider{cp}, secretpool.ProviderConfig)
	if err != nil {
		t.Fatal(err)
	}
	if carry, err = secretcol.NewRowBound(sp, schema.LoginChallengesCarry); err != nil {
		t.Fatal(err)
	}
	if totpKey, err = secretcol.New(sp, schema.UsersTotpKey); err != nil {
		t.Fatal(err)
	}
	return carry, totpKey
}

func newStore(t *testing.T) (*loginstore.Store, *pgxpool.Pool) {
	t.Helper()
	pool := dbtest.New(t)
	carry, totpKey := columns(t)
	s, err := loginstore.New(loginstore.Deps{
		Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), rbacstore.Singletons{}),
		Audit: audit.New(), Positions: writepos.New(), Carry: carry, TOTPKey: totpKey, ProviderSecret: providerSecretColumn(t),
	})
	if err != nil {
		t.Fatal(err)
	}
	return s, pool
}

// requestCtx has the request id and the client address a login audit entry needs.
func requestCtx(t *testing.T) context.Context {
	t.Helper()
	ctx := requestctx.WithRequestID(t.Context(), "request-1")
	return requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
}

func exec(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

// insertUser adds a user with a policy of the limit of concurrent logins (nil for none).
func insertUser(t *testing.T, pool *pgxpool.Pool, name string, limit *int32) entity.UserID {
	t.Helper()
	ctx := t.Context()
	var domainID uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO domains (name, state) VALUES ('d-'||$1::text, 'ready') RETURNING id`, name).Scan(&domainID); err != nil {
		t.Fatal(err)
	}
	exec(t, pool, `INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ('p-'||$1::text, 0, 0, 0, 0)`, name)
	var id uuid.UUID
	err := pool.QueryRow(ctx, `WITH rp AS (INSERT INTO resource_policies (name, default_for_unspecified, max_concurrent_logins) VALUES (gen_random_uuid()::text, 'UNLIMITED', $3) RETURNING id),
		sp AS (INSERT INTO storage_policies (name) VALUES (gen_random_uuid()::text) RETURNING id)
		INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id, password, email_verified)
		SELECT $1::text, $1::text||'@example.com', $2, 'user', 'p-'||$1::text, false, rp.id, sp.id, 'pbkdf2_sha256$1$aa$bb', true FROM rp, sp RETURNING id`,
		name, domainID, limit).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.UserKind](id)
}

func unique() string {
	s := uuid.Must(uuid.NewV7()).String()
	return "u" + s[len(s)-8:]
}

func provider(t *testing.T, s *loginstore.Store) login.Instance {
	t.Helper()
	inst, ok, err := s.InstanceBySlug(t.Context(), "password")
	if err != nil || !ok {
		t.Fatalf("the built-in instance: %v, %v", ok, err)
	}
	return inst
}

func secret(t *testing.T) []byte {
	t.Helper()
	s, err := login.NewSecret(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return s.Hash
}

func TestAUserIsFoundByEmailAndByUsername(t *testing.T) {
	s, pool := newStore(t)
	name := unique()
	id := insertUser(t, pool, name, nil)
	for _, key := range []string{name, name + "@example.com"} {
		f, ok, err := s.UserByName(t.Context(), key)
		if err != nil || !ok || f.ID != id || !f.Active || f.PasswordHash == nil {
			t.Errorf("UserByName(%q) = %+v, %v, %v", key, f, ok, err)
		}
	}
	if _, ok, err := s.UserByName(t.Context(), name+"x"); err != nil || ok {
		t.Errorf("an unknown name was found: %v, %v", ok, err)
	}
}

func TestAUserIsFoundByTheEmailInAnyCase(t *testing.T) {
	s, pool := newStore(t)
	name := unique()
	id := insertUser(t, pool, name, nil)
	for _, key := range []string{strings.ToUpper(name) + "@EXAMPLE.com", name + "@Example.COM"} {
		f, ok, err := s.UserByName(t.Context(), key)
		if err != nil || !ok || f.ID != id || f.Email != name+"@example.com" {
			t.Errorf("UserByName(%q) = %+v, %v, %v", key, f, ok, err)
		}
	}
	// The username is compared as it is stored.
	if _, ok, err := s.UserByName(t.Context(), strings.ToUpper(name)); err != nil || ok {
		t.Errorf("a username in another case was found: %v, %v", ok, err)
	}
}

func TestTheEmailOfTheSameCaseWinsOverAnotherCase(t *testing.T) {
	s, pool := newStore(t)
	lower := unique()
	upper := strings.ToUpper(lower)
	lowerID := insertUser(t, pool, lower, nil)
	upperID := insertUser(t, pool, upper, nil)
	for key, want := range map[string]entity.UserID{lower + "@example.com": lowerID, upper + "@example.com": upperID} {
		f, ok, err := s.UserByName(t.Context(), key)
		if err != nil || !ok || f.ID != want {
			t.Errorf("UserByName(%q) = %+v, %v, %v; want %v", key, f, ok, err, want)
		}
	}
}

func TestAnExactUsernameOrEmailWinsOverTheEmailInAnotherCase(t *testing.T) {
	s, pool := newStore(t)
	lower := unique()
	upper := strings.ToUpper(lower)
	lowerID := insertUser(t, pool, lower, nil)
	upperID := insertUser(t, pool, upper, nil)
	// A username that is the email of another user in another case: the username wins.
	named := insertUser(t, pool, unique(), nil)
	exec(t, pool, `UPDATE users SET username = $2 WHERE id = $1`, named.UUID(), "Mixed"+lower+"@example.com")
	for key, want := range map[string]entity.UserID{
		lower + "@example.com":           lowerID,
		upper + "@example.com":           upperID,
		"Mixed" + lower + "@example.com": named,
	} {
		f, ok, err := s.UserByName(t.Context(), key)
		if err != nil || !ok || f.ID != want {
			t.Errorf("UserByName(%q) = %+v, %v, %v; want %v", key, f, ok, err, want)
		}
	}
	// The username of a user and the email of another one that match in lower case: the username
	// is exact, so it wins over the email in another case.
	other := unique()
	otherID := insertUser(t, pool, other, nil)
	exec(t, pool, `UPDATE users SET email = $2 WHERE id = $1`, otherID.UUID(), "x"+other+"@example.com")
	holder := insertUser(t, pool, unique(), nil)
	exec(t, pool, `UPDATE users SET username = $2 WHERE id = $1`, holder.UUID(), "X"+other+"@example.com")
	f, ok, err := s.UserByName(t.Context(), "X"+other+"@example.com")
	if err != nil || !ok || f.ID != holder {
		t.Errorf("the username holder = %+v, %v, %v; want %v", f, ok, err, holder)
	}
}

func TestANameThatTwoEmailsMatchInAnotherCaseIsNoUser(t *testing.T) {
	s, pool := newStore(t)
	lower := "ab" + unique()
	insertUser(t, pool, lower, nil)
	insertUser(t, pool, strings.ToUpper(lower), nil)
	// A third spelling matches both emails in lower case only: ambiguous, as no user.
	third := "Ab" + lower[2:] + "@example.com"
	if f, ok, err := s.UserByName(t.Context(), third); err != nil || ok {
		t.Errorf("UserByName(%q) = %+v, %v, %v; want no user", third, f, ok, err)
	}
	// One user whose email matches in lower case only is that user.
	single := unique()
	id := insertUser(t, pool, single, nil)
	if f, ok, err := s.UserByName(t.Context(), strings.ToUpper(single)+"@example.com"); err != nil || !ok || f.ID != id {
		t.Errorf("the one user = %+v, %v, %v; want %v", f, ok, err, id)
	}
}

func TestTheInstancesAreTheEnabledOnesInRankOrder(t *testing.T) {
	s, _ := newStore(t)
	inst := provider(t, s)
	if inst.Kind != "password" || !inst.Enabled {
		t.Fatalf("inst = %+v", inst)
	}
	byID, ok, err := s.InstanceByID(t.Context(), inst.ID)
	if err != nil || !ok || byID.Slug != "password" {
		t.Errorf("InstanceByID = %+v, %v, %v", byID, ok, err)
	}
	list, err := s.Instances(t.Context())
	if err != nil || len(list) == 0 {
		t.Errorf("Instances = %+v, %v", list, err)
	}
}

func TestAChallengeIsUsedOnceAndOnlyWithItsStartCookie(t *testing.T) {
	s, pool := newStore(t)
	user := insertUser(t, pool, unique(), nil)
	inst := provider(t, s)
	token, start, other := secret(t), secret(t), secret(t)
	now := time.Now()
	err := s.IssueChallenge(t.Context(), login.NewChallenge{
		TokenHash: token, StartCookieHash: start, ProviderID: inst.ID, UserID: &user,
		Status: login.StatusPasswordChangeRequired, CreatedAt: now, ExpiresAt: now.Add(time.Minute),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.ConsumeChallenge(t.Context(), login.ChallengeRef{TokenHash: token, StartCookieHash: other}, now); err != nil || ok {
		t.Fatalf("another start cookie used the challenge: %v, %v", ok, err)
	}
	ref := login.ChallengeRef{TokenHash: token, StartCookieHash: start}
	if _, ok, err := s.PeekChallenge(t.Context(), ref, now); err != nil || !ok {
		t.Fatalf("the challenge was lost: %v, %v", ok, err)
	}
	c, ok, err := s.ConsumeChallenge(t.Context(), ref, now)
	if err != nil || !ok || c.Status != login.StatusPasswordChangeRequired || c.UserID == nil || *c.UserID != user {
		t.Fatalf("consume = %+v, %v, %v", c, ok, err)
	}
	if _, ok, _ := s.ConsumeChallenge(t.Context(), ref, now); ok {
		t.Error("a challenge was used twice")
	}
}

func TestAnExpiredChallengeIsNotFoundAndIssueKeepsOnePerStartCookie(t *testing.T) {
	s, pool := newStore(t)
	user := insertUser(t, pool, unique(), nil)
	inst := provider(t, s)
	start := secret(t)
	now := time.Now()
	issue := func(token []byte) {
		t.Helper()
		err := s.IssueChallenge(t.Context(), login.NewChallenge{
			TokenHash: token, StartCookieHash: start, ProviderID: inst.ID, UserID: &user,
			Status: login.StatusSessionLimit, CreatedAt: now, ExpiresAt: now.Add(time.Minute),
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	first, second := secret(t), secret(t)
	issue(first)
	issue(second)
	if _, ok, _ := s.PeekChallenge(t.Context(), login.ChallengeRef{TokenHash: first, StartCookieHash: start}, now); ok {
		t.Error("the earlier challenge of the cookie is still there")
	}
	if _, ok, _ := s.PeekChallenge(t.Context(), login.ChallengeRef{TokenHash: second, StartCookieHash: start}, now.Add(2*time.Minute)); ok {
		t.Error("an expired challenge was found")
	}
	third := secret(t)
	c, ok, err := s.ReissueChallenge(t.Context(), login.Reissue{StartCookieHash: start, NewTokenHash: third, ExpiresAt: now.Add(time.Hour)}, now)
	if err != nil || !ok || c.Status != login.StatusSessionLimit {
		t.Fatalf("reissue = %+v, %v, %v", c, ok, err)
	}
	if _, ok, _ := s.PeekChallenge(t.Context(), login.ChallengeRef{TokenHash: third, StartCookieHash: start}, now); !ok {
		t.Error("the reissued challenge is not found")
	}
}

func complete(t *testing.T, s *loginstore.Store, user entity.UserID, ends ...entity.LoginSessionID) (login.Completed, []byte) {
	t.Helper()
	inst := provider(t, s)
	hash := secret(t)
	ip := netip.MustParseAddr("192.0.2.7")
	now := time.Now()
	done, err := s.Complete(t.Context(), login.Completion{
		UserID: user, ProviderID: inst.ID, Now: now, SessionTokenHash: hash, SessionExpiresAt: now.Add(time.Hour), ClientIP: &ip, EndSessionIDs: ends,
	})
	if err != nil {
		t.Fatal(err)
	}
	return done, hash
}

func TestTheSessionLimitHoldsUntilASessionIsEnded(t *testing.T) {
	s, pool := newStore(t)
	one := int32(1)
	user := insertUser(t, pool, unique(), &one)
	first, hash := complete(t, s, user)
	if !first.Created {
		t.Fatalf("the first session was not created: %+v", first)
	}
	second, _ := complete(t, s, user)
	if second.Created || len(second.Sessions) != 1 {
		t.Fatalf("second = %+v, want the one session that holds the limit", second)
	}
	held := second.Sessions[0].ID
	third, _ := complete(t, s, user, held)
	if !third.Created {
		t.Fatalf("third = %+v, want the session after ending the held one", third)
	}
	if ok, err := s.RevokeSession(t.Context(), hash, nil, time.Now()); err != nil || ok {
		t.Errorf("the ended session was revoked again: %v, %v", ok, err)
	}
	var results []string
	rows, err := pool.Query(t.Context(), `SELECT result FROM login_history WHERE user_id = $1 ORDER BY created_at, id`, user.UUID())
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var r string
		if err := rows.Scan(&r); err != nil {
			t.Fatal(err)
		}
		results = append(results, r)
	}
	if len(results) != 3 || results[0] != "success" || results[1] != "evicted" || results[2] != "success" {
		t.Errorf("history = %v, want success, evicted, success", results)
	}
}

func TestANewPasswordRevokesTheOtherSessions(t *testing.T) {
	s, pool := newStore(t)
	user := insertUser(t, pool, unique(), nil)
	_, old := complete(t, s, user)
	exec(t, pool, `UPDATE users SET need_password_change = true WHERE id = $1`, user.UUID())
	inst := provider(t, s)
	hash := secret(t)
	now := time.Now()
	newHash := "pbkdf2_sha256$1$aa$cc"
	done, err := s.Complete(requestCtx(t), login.Completion{
		UserID: user, ProviderID: inst.ID, Now: now, SessionTokenHash: hash, SessionExpiresAt: now.Add(time.Hour), NewPasswordHash: &newHash,
	})
	if err != nil || !done.Created {
		t.Fatalf("complete = %+v, %v", done, err)
	}
	f, _, err := s.UserByID(t.Context(), user)
	if err != nil || f.NeedPasswordChange || f.PasswordHash == nil || *f.PasswordHash != newHash {
		t.Errorf("facts = %+v, %v", f, err)
	}
	if ok, err := s.RevokeSession(t.Context(), old, nil, now); err != nil || ok {
		t.Errorf("the old session survived the password change: %v, %v", ok, err)
	}
	if ok, err := s.RevokeSession(t.Context(), hash, nil, now); err != nil || !ok {
		t.Errorf("the new session is not active: %v, %v", ok, err)
	}
}

func TestRecordHistoryWritesTheRow(t *testing.T) {
	s, pool := newStore(t)
	user := insertUser(t, pool, unique(), nil)
	f, _, _ := s.UserByID(t.Context(), user)
	ip := netip.MustParseAddr("192.0.2.9")
	if err := s.RecordHistory(t.Context(), login.History{UserID: user, DomainID: f.DomainID, Result: login.HistoryInvalidCredentials, ClientIP: &ip}); err != nil {
		t.Fatal(err)
	}
	var n int
	err := pool.QueryRow(t.Context(), `SELECT count(*) FROM login_history WHERE user_id = $1 AND result = 'failed_invalid_credentials'`, user.UUID()).Scan(&n)
	if err != nil || n != 1 {
		t.Errorf("rows = %d, %v", n, err)
	}
}

func TestLookupSessionReadsTheSessionAndRecordsTheAccess(t *testing.T) {
	s, pool := newStore(t)
	user := insertUser(t, pool, unique(), nil)
	inst := provider(t, s)
	token, err := login.NewSecret(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	done, err := s.Complete(t.Context(), login.Completion{UserID: user, ProviderID: inst.ID, Now: now, SessionTokenHash: token.Hash, SessionExpiresAt: now.Add(time.Hour)})
	if err != nil || !done.Created {
		t.Fatalf("complete = %+v, %v", done, err)
	}
	cred, ok, err := s.LookupSession(t.Context(), token.Hash)
	if err != nil || !ok || cred.UserID != user || !cred.Active || !cred.UserActive || cred.LastAccessedAt != nil || !cred.Valid(now, login.DefaultSessionIdleLimit) {
		t.Fatalf("cred = %+v, %v, %v", cred, ok, err)
	}
	if err := s.TouchSession(t.Context(), cred.ID, now, time.Minute); err != nil {
		t.Fatal(err)
	}
	cred, _, _ = s.LookupSession(t.Context(), token.Hash)
	if cred.LastAccessedAt == nil {
		t.Fatal("the access was not recorded")
	}
	if revoked, err := s.RevokeSession(t.Context(), token.Hash, nil, now); err != nil || !revoked {
		t.Fatalf("revoke = %v, %v", revoked, err)
	}
	cred, _, _ = s.LookupSession(t.Context(), token.Hash)
	if cred.Valid(now, login.DefaultSessionIdleLimit) {
		t.Error("a revoked session is valid")
	}
	if _, ok, _ := s.LookupSession(t.Context(), secret(t)); ok {
		t.Error("an unknown token was found")
	}
}

func TestAPasswordChangeWritesNoHistoryRowOfItsOwn(t *testing.T) {
	s, pool := newStore(t)
	user := insertUser(t, pool, unique(), nil)
	inst := provider(t, s)
	now := time.Now()
	newHash := "pbkdf2_sha256$1$aa$cc"
	done, err := s.Complete(requestCtx(t), login.Completion{
		UserID: user, ProviderID: inst.ID, Now: now, SessionTokenHash: secret(t), SessionExpiresAt: now.Add(time.Hour), NewPasswordHash: &newHash,
	})
	if err != nil || !done.Created {
		t.Fatalf("complete = %+v, %v", done, err)
	}
	var revoked, success int
	err = pool.QueryRow(t.Context(), `SELECT count(*) FILTER (WHERE result = 'revoked_by_user'), count(*) FILTER (WHERE result = 'success') FROM login_history WHERE user_id = $1`, user.UUID()).Scan(&revoked, &success)
	if err != nil || revoked != 0 || success != 1 {
		t.Errorf("revoked_by_user rows = %d, success rows = %d, %v; want 0 and 1", revoked, success, err)
	}
	var entries int
	err = pool.QueryRow(t.Context(), `SELECT count(*) FROM audit_logs WHERE action_name = 'update_user' AND triggered_by = $1 AND acted_as = $1 AND status = 'success'`, user.UUID()).Scan(&entries)
	if err != nil || entries != 1 {
		t.Errorf("update_user audit entries = %d, %v; want 1", entries, err)
	}
}

func TestCompleteOfAUserWhoIsGoneWritesNothing(t *testing.T) {
	s, _ := newStore(t)
	inst := provider(t, s)
	now := time.Now()
	gone := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	done, err := s.Complete(requestCtx(t), login.Completion{UserID: gone, ProviderID: inst.ID, Now: now, SessionTokenHash: secret(t), SessionExpiresAt: now.Add(time.Hour)})
	if err != nil || !done.UserGone || done.Created {
		t.Fatalf("complete = %+v, %v; want UserGone", done, err)
	}
}

// ReadPublic reads the public scope from the Gate, so a store with no Gate would panic at its
// first read.
func TestNewRequiresWhatTheEnvNeeds(t *testing.T) {
	pools := db.NewPools(nil, nil, nil, "")
	gate := rbacstore.NewGate(rbacstore.NewReader(), rbacstore.Singletons{})
	carry, totpKey := columns(t)
	cp, err := secretpool.NewConfigProvider(secretpool.ConfigProviderOptions{ActiveKeyID: "v1", Keys: map[string]string{"v1": testKey}})
	if err != nil {
		t.Fatal(err)
	}
	sp, err := secretpool.NewPool([]secretpool.KeyProvider{cp}, secretpool.ProviderConfig)
	if err != nil {
		t.Fatal(err)
	}
	plainCarry, err := secretcol.New(sp, schema.LoginChallengesCarry)
	if err != nil {
		t.Fatal(err)
	}
	boundKey, err := secretcol.NewRowBound(sp, schema.UsersTotpKey)
	if err != nil {
		t.Fatal(err)
	}
	full := loginstore.Deps{Pools: pools, Gate: gate, Audit: audit.New(), Positions: writepos.New(), Carry: carry, TOTPKey: totpKey, ProviderSecret: providerSecretColumn(t)}
	without := func(mod func(*loginstore.Deps)) loginstore.Deps {
		d := full
		mod(&d)
		return d
	}
	for name, d := range map[string]loginstore.Deps{
		"no pools":              without(func(d *loginstore.Deps) { d.Pools = nil }),
		"no gate":               without(func(d *loginstore.Deps) { d.Gate = nil }),
		"no audit":              without(func(d *loginstore.Deps) { d.Audit = nil }),
		"no positions":          without(func(d *loginstore.Deps) { d.Positions = nil }),
		"no carry":              without(func(d *loginstore.Deps) { d.Carry = nil }),
		"a carry not tied":      without(func(d *loginstore.Deps) { d.Carry = plainCarry }),
		"no key":                without(func(d *loginstore.Deps) { d.TOTPKey = nil }),
		"a key tied to its row": without(func(d *loginstore.Deps) { d.TOTPKey = boundKey }),
		"no provider secret":    without(func(d *loginstore.Deps) { d.ProviderSecret = nil }),
	} {
		if _, err := loginstore.New(d); err == nil {
			t.Errorf("%s: New accepted the deps", name)
		}
	}
	if _, err := loginstore.New(full); err != nil {
		t.Errorf("complete deps: %v", err)
	}
}

func TestAUserWhoHasNotVerifiedTheEmailMayNotLogIn(t *testing.T) {
	s, pool := newStore(t)
	name := unique()
	user := insertUser(t, pool, name, nil)
	facts, ok, err := s.UserByName(t.Context(), name)
	if err != nil || !ok || !facts.EmailVerified || !facts.MayLogin() {
		t.Fatalf("facts = %+v, %v, %v; want a user who may log in", facts, ok, err)
	}
	exec(t, pool, `UPDATE users SET email_verified = false WHERE id = $1`, user.UUID())
	facts, _, _ = s.UserByName(t.Context(), name)
	if facts.EmailVerified || facts.MayLogin() {
		t.Errorf("facts = %+v, want a user who may not log in", facts)
	}
	inst := provider(t, s)
	token := secret(t)
	now := time.Now()
	exec(t, pool, `UPDATE users SET email_verified = true WHERE id = $1`, user.UUID())
	if done, err := s.Complete(t.Context(), login.Completion{UserID: user, ProviderID: inst.ID, Now: now, SessionTokenHash: token, SessionExpiresAt: now.Add(time.Hour)}); err != nil || !done.Created {
		t.Fatalf("complete = %+v, %v", done, err)
	}
	exec(t, pool, `UPDATE users SET email_verified = false WHERE id = $1`, user.UUID())
	cred, ok, err := s.LookupSession(t.Context(), token)
	if err != nil || !ok || cred.Valid(now, login.DefaultSessionIdleLimit) {
		t.Errorf("cred = %+v, %v, %v; the session of an unverified user must not be valid", cred, ok, err)
	}
}

// A challenge of an input step has no user and keeps its carry encrypted for its row.
func TestAChallengeOfAnInputStepKeepsItsCarryEncryptedAndHasNoUser(t *testing.T) {
	s, pool := newStore(t)
	inst := provider(t, s)
	token, start := secret(t), secret(t)
	now := time.Now()
	carry := []byte(`{"v":1,"username":"lara","method":"a2VwdA=="}`)
	err := s.IssueChallenge(t.Context(), login.NewChallenge{
		TokenHash: token, StartCookieHash: start, ProviderID: inst.ID, Status: login.StatusInputRequired, Carry: carry, CreatedAt: now, ExpiresAt: now.Add(time.Minute),
	})
	if err != nil {
		t.Fatal(err)
	}
	var stored string
	if err := pool.QueryRow(t.Context(), `SELECT carry FROM login_challenges WHERE token_hash = $1`, token).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stored, "lara") || !strings.HasPrefix(stored, "bai-enc:") {
		t.Errorf("the stored carry is not encrypted: %q", stored)
	}
	ref := login.ChallengeRef{TokenHash: token, StartCookieHash: start}
	peeked, ok, err := s.PeekChallenge(t.Context(), ref, now)
	if err != nil || !ok || peeked.UserID != nil || string(peeked.Carry) != string(carry) || peeked.Status != login.StatusInputRequired {
		t.Fatalf("peek = %+v, %v, %v", peeked, ok, err)
	}
	next := secret(t)
	re, ok, err := s.ReissueChallenge(t.Context(), login.Reissue{StartCookieHash: start, NewTokenHash: next, ExpiresAt: now.Add(2 * time.Minute)}, now)
	if err != nil || !ok || string(re.Carry) != string(carry) {
		t.Fatalf("reissue = %+v, %v, %v", re, ok, err)
	}
	used, ok, err := s.ConsumeChallenge(t.Context(), login.ChallengeRef{TokenHash: next, StartCookieHash: start}, now)
	if err != nil || !ok || string(used.Carry) != string(carry) {
		t.Fatalf("consume = %+v, %v, %v", used, ok, err)
	}
}

// The read of one instance decrypts its secret and the list does not read it.
func TestTheReadOfOneInstanceHasItsSecretDecrypted(t *testing.T) {
	s, pool := newStore(t)
	providerSecret := providerSecretColumn(t)
	stored, err := providerSecret.Encrypt(t.Context(), `{"bind_password":"s3cret"}`)
	if err != nil {
		t.Fatal(err)
	}
	slug := "ldap-" + unique()
	exec(t, pool, `INSERT INTO auth_providers (slug, kind, name, rank, settings, secret) VALUES ($1, 'ldap', 'Directory', 50, '{}', $2)`, slug, stored)
	inst, ok, err := s.InstanceBySlug(t.Context(), slug)
	if err != nil || !ok || string(inst.Secret) != `{"bind_password":"s3cret"}` {
		t.Fatalf("InstanceBySlug = %+v, %v, %v", inst, ok, err)
	}
	byID, ok, err := s.InstanceByID(t.Context(), inst.ID)
	if err != nil || !ok || string(byID.Secret) != string(inst.Secret) {
		t.Fatalf("InstanceByID = %+v, %v, %v", byID, ok, err)
	}
	list, err := s.Instances(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range list {
		if l.Secret != nil {
			t.Errorf("the list carries the secret of %s", l.Slug)
		}
	}
}
