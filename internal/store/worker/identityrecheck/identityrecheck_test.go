package workeridentityrecheck_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/identityrecheck"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
	workeridentityrecheck "github.com/lablup/backend.ai/internal/store/worker/identityrecheck"
)

type env struct {
	pool  *pgxpool.Pool
	store *workeridentityrecheck.Store
}

func newEnv(t *testing.T) env {
	t.Helper()
	pool := dbtest.New(t)
	secrets, err := secretcol.Config{}.Pool()
	if err != nil {
		t.Fatal(err)
	}
	s, err := workeridentityrecheck.New(pool, secrets)
	if err != nil {
		t.Fatal(err)
	}
	return env{pool: pool, store: s}
}

func (e env) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := e.pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func (e env) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(t.Context(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

// user adds a user and returns its id and its domain.
func (e env) user(t *testing.T) (uuid.UUID, uuid.UUID) {
	t.Helper()
	name := "u" + uuid.Must(uuid.NewV7()).String()[24:]
	var domainID, id uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO domains (name, state) VALUES ('d-'||$1::text, 'ready') RETURNING id`, name).Scan(&domainID); err != nil {
		t.Fatal(err)
	}
	e.exec(t, `INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ('p-'||$1::text, 0, 0, 0, 0)`, name)
	err := e.pool.QueryRow(t.Context(), `WITH rp AS (INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id),
		sp AS (INSERT INTO storage_policies (name) VALUES (gen_random_uuid()::text) RETURNING id)
		INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id, password, email_verified)
		SELECT $1::text, $1::text||'@example.com', $2, 'user', 'p-'||$1::text, false, rp.id, sp.id, 'pbkdf2_sha256$1$aa$bb', true FROM rp, sp RETURNING id`,
		name, domainID).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id, domainID
}

// provider adds an enabled instance of the kind and returns its id.
func (e env) provider(t *testing.T, kind string, enabled bool) uuid.UUID {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	e.exec(t, `INSERT INTO auth_providers (id, slug, kind, name, enabled, settings) VALUES ($1, 'p-'||$2::text, $3, 'Directory', $4, '{}')`, id, id.String()[24:], kind, enabled)
	return id
}

// identity links a new user to the instance, last rechecked `age` ago.
func (e env) identity(t *testing.T, provider, user uuid.UUID, age time.Duration) uuid.UUID {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	e.exec(t, `INSERT INTO user_identities (id, auth_provider_id, issuer, subject, user_id, rechecked_at)
		VALUES ($1::uuid, $2, 'iss', $1::uuid::text, $3, now() - make_interval(secs => $4::double precision))`, id, provider, user, age.Seconds())
	return id
}

func TestClaimTakesTheDueIdentitiesOfEnabledInstancesOnce(t *testing.T) {
	e := newEnv(t)
	user, _ := e.user(t)
	other, _ := e.user(t)
	third, _ := e.user(t)
	on, off := e.provider(t, "ldap", true), e.provider(t, "ldap", false)
	due := e.identity(t, on, user, 2*time.Hour)
	e.identity(t, on, other, time.Minute)
	e.identity(t, off, third, 2*time.Hour)
	got, err := e.store.Claim(t.Context(), []string{"ldap"}, time.Hour, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != due || got[0].Kind != "ldap" || got[0].Unavailable != 0 {
		t.Fatalf("claimed = %+v, want only the due identity of the enabled instance", got)
	}
	again, err := e.store.Claim(t.Context(), []string{"ldap"}, time.Hour, 10)
	if err != nil || len(again) != 0 {
		t.Fatalf("a claimed identity was taken again: %+v, %v", again, err)
	}
}

func TestClaimSkipsAKindThatIsNotAskedAndADisabledExtension(t *testing.T) {
	e := newEnv(t)
	user, _ := e.user(t)
	other, _ := e.user(t)
	ldap, hook := e.provider(t, "ldap", true), e.provider(t, "webhook", true)
	e.identity(t, ldap, user, 2*time.Hour)
	e.identity(t, hook, other, 2*time.Hour)
	e.exec(t, `INSERT INTO entity_extensions (kind, name, enabled) VALUES ('auth_provider', 'webhook', false) ON CONFLICT (kind, name) DO UPDATE SET enabled = false`)
	got, err := e.store.Claim(t.Context(), []string{"ldap", "webhook"}, time.Hour, 10)
	if err != nil || len(got) != 1 || got[0].Kind != "ldap" {
		t.Fatalf("claimed = %+v, %v; want the ldap identity only", got, err)
	}
}

func TestTwoPassesNeverClaimOneIdentityAtTheSameTime(t *testing.T) {
	e := newEnv(t)
	p := e.provider(t, "ldap", true)
	for range 6 {
		u, _ := e.user(t)
		e.identity(t, p, u, 2*time.Hour)
	}
	type result struct {
		n   int
		err error
	}
	results := make(chan result, 2)
	for range 2 {
		go func() {
			got, err := e.store.Claim(t.Context(), []string{"ldap"}, time.Hour, 6)
			results <- result{len(got), err}
		}()
	}
	total := 0
	for range 2 {
		r := <-results
		if r.err != nil {
			t.Fatal(r.err)
		}
		total += r.n
	}
	if total != 6 {
		t.Fatalf("the passes claimed %d identities, want 6 in all", total)
	}
}

func TestCountUnavailableAddsOneAndConfirmResets(t *testing.T) {
	e := newEnv(t)
	user, _ := e.user(t)
	id := e.identity(t, e.provider(t, "ldap", true), user, 2*time.Hour)
	target := identityrecheck.Target{ID: id}
	for want := 1; want <= 2; want++ {
		if n, err := e.store.CountUnavailable(t.Context(), target); err != nil || n != want {
			t.Fatalf("CountUnavailable = %d, %v; want %d", n, err, want)
		}
	}
	if err := e.store.Confirm(t.Context(), target); err != nil {
		t.Fatal(err)
	}
	if n := e.count(t, `SELECT recheck_unavailable_count FROM user_identities WHERE id = $1`, id); n != 0 {
		t.Fatalf("count = %d after the confirm, want 0", n)
	}
}

func TestReplaceTokenOnlyWhileTheStoredTokenIsTheOneRead(t *testing.T) {
	e := newEnv(t)
	user, _ := e.user(t)
	id := e.identity(t, e.provider(t, "ldap", true), user, 2*time.Hour)
	e.exec(t, `UPDATE user_identities SET recheck_unavailable_count = 2 WHERE id = $1`, id)
	got, err := e.store.Claim(t.Context(), []string{"ldap"}, time.Hour, 1)
	if err != nil || len(got) != 1 {
		t.Fatalf("claim = %+v, %v", got, err)
	}
	target := got[0]
	if target.StoredToken != nil {
		t.Fatalf("an identity with no token has the stored form %v", *target.StoredToken)
	}
	if ok, err := e.store.ReplaceToken(t.Context(), target, "first"); err != nil || !ok {
		t.Fatalf("the first replace = %v, %v; want it replaced", ok, err)
	}
	if n := e.count(t, `SELECT recheck_unavailable_count FROM user_identities WHERE id = $1`, id); n != 0 {
		t.Errorf("count = %d after the replace, want 0", n)
	}
	// The same target again: the stored token is no longer the one it read.
	if ok, err := e.store.ReplaceToken(t.Context(), target, "second"); err != nil || ok {
		t.Fatalf("a stale replace = %v, %v; want it refused", ok, err)
	}
}

func TestRevokeEndsTheSessionsAndTokensOfTheUserAndWritesTheHistory(t *testing.T) {
	e := newEnv(t)
	user, domainID := e.user(t)
	bystander, _ := e.user(t)
	p := e.provider(t, "ldap", true)
	id := e.identity(t, p, user, 2*time.Hour)
	for _, owner := range []uuid.UUID{user, user, bystander} {
		e.exec(t, `INSERT INTO login_sessions (user_id, token_hash, expires_at, status) VALUES ($1, sha256(gen_random_uuid()::text::bytea), now() + interval '1 day', 'active')`, owner)
	}
	for i, kind := range []string{"cli", "personal"} {
		e.exec(t, `INSERT INTO user_tokens (user_id, kind, name, token_hash, expires_at) VALUES ($1, $2, $3, sha256(gen_random_uuid()::text::bytea), now() + interval '1 day')`, user, kind, "t"+string(rune('a'+i)))
	}
	e.exec(t, `UPDATE user_identities SET recheck_unavailable_count = 2 WHERE id = $1`, id)
	revoked, err := e.store.Revoke(t.Context(), identityrecheck.Target{ID: id, UserID: entity.NewID[entity.UserKind](user)}, "gone")
	if err != nil || revoked.Sessions != 2 || revoked.Tokens != 2 {
		t.Fatalf("Revoke = %+v, %v; want 2 sessions and 2 tokens", revoked, err)
	}
	if n := e.count(t, `SELECT count(*) FROM login_sessions WHERE user_id = $1 AND status = 'active'`, user); n != 0 {
		t.Errorf("%d active sessions left", n)
	}
	if n := e.count(t, `SELECT count(*) FROM login_sessions WHERE user_id = $1 AND status = 'revoked' AND invalidated_at IS NOT NULL`, user); n != 2 {
		t.Errorf("%d revoked sessions, want 2", n)
	}
	if n := e.count(t, `SELECT count(*) FROM user_tokens WHERE user_id = $1 AND revoked_at IS NULL`, user); n != 0 {
		t.Errorf("%d live tokens left", n)
	}
	if n := e.count(t, `SELECT count(*) FROM login_sessions WHERE user_id = $1 AND status = 'active'`, bystander); n != 1 {
		t.Errorf("another user has %d active sessions, want 1", n)
	}
	if n := e.count(t, `SELECT count(*) FROM login_history WHERE user_id = $1 AND domain_id = $2 AND result = 'revoked_by_admin' AND fail_reason = 'gone'`, user, domainID); n != 2 {
		t.Errorf("%d history rows, want 2", n)
	}
	if n := e.count(t, `SELECT recheck_unavailable_count FROM user_identities WHERE id = $1`, id); n != 0 {
		t.Errorf("count = %d after the revoke, want 0", n)
	}
	// A second revoke finds nothing and writes no history.
	if again, err := e.store.Revoke(t.Context(), identityrecheck.Target{ID: id, UserID: entity.NewID[entity.UserKind](user)}, "gone"); err != nil || again != (identityrecheck.Revoked{}) {
		t.Fatalf("a second revoke = %+v, %v", again, err)
	}
	if n := e.count(t, `SELECT count(*) FROM login_history WHERE user_id = $1`, user); n != 2 {
		t.Errorf("%d history rows after a second revoke, want 2", n)
	}
}
