package app_test

import (
	"bytes"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/manager/app"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// insertSuperadmin inserts a superadmin user with the email name@example.com.
func insertSuperadmin(t *testing.T, pool *pgxpool.Pool, name string) uuid.UUID {
	t.Helper()
	return insertUserWithRole(t, pool, name, "superadmin")
}

// insertUserWithRole inserts a user of the role with the email name@example.com.
func insertUserWithRole(t *testing.T, pool *pgxpool.Pool, name, role string) uuid.UUID {
	t.Helper()
	ctx := t.Context()
	var domainID uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO domains (name, state) VALUES ('d-'||$1::text, 'ready') RETURNING id`, name).Scan(&domainID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ('p-'||$1::text, 0, 0, 0, 0)`, name); err != nil {
		t.Fatal(err)
	}
	var id uuid.UUID
	err := pool.QueryRow(ctx, `WITH rp AS (INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id),
		sp AS (INSERT INTO storage_policies (name) VALUES (gen_random_uuid()::text) RETURNING id)
		INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id)
		SELECT $1::text, $1::text||'@example.com', $2, $3::text, 'p-'||$1::text, false, rp.id, sp.id FROM rp, sp RETURNING id`, name, domainID, role).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func tokenArgs(t *testing.T, pool *pgxpool.Pool, rest ...string) []string {
	t.Helper()
	return append([]string{"issue", "--postgres-url", dbtest.URL(t, pool)}, rest...)
}

// issueToken runs `manager token issue` and returns the plain token it prints.
func issueToken(t *testing.T, pool *pgxpool.Pool, flags ...string) string {
	t.Helper()
	var out, errOut bytes.Buffer
	args := tokenArgs(t, pool, flags...)
	if code := app.RunToken(t.Context(), args, app.Streams{Getenv: noEnv, Stdout: &out, Stderr: &errOut}); code != 0 {
		t.Fatalf("token issue = %d, stderr %q", code, errOut.String())
	}
	token := strings.TrimSpace(out.String())
	if !strings.HasPrefix(token, "bai_personal_") || strings.Contains(token, "\n") {
		t.Fatalf("stdout = %q, want the token alone", out.String())
	}
	return token
}

// startedTokenServer runs the production assembly with no Authenticator option: the server
// authenticates with the tokens it issued.
func startedTokenServer(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	c, err := app.Options{ListenAddr: "127.0.0.1:0", Postgres: db.Options{URL: dbtest.URL(t, pool)}}.Complete()
	if err != nil {
		t.Fatal(err)
	}
	s, err := app.New(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Stop(t.Context()) })
	if err := s.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	return "http://" + s.Addr().String() + app.APIPrefix + "/v2/user-tokens"
}

func noEnv(string) string { return "" }

func TestAnIssuedTokenAuthenticatesTheRequestsOfItsUser(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	alice, bob := insertSuperadmin(t, pool, "tok-alice"), insertSuperadmin(t, pool, "tok-bob")
	aliceToken := issueToken(t, pool, "--user", "tok-alice@example.com", "--name", "ci")
	issueToken(t, pool, "--user", "tok-bob@example.com", "--name", "laptop", "--expires", "30d")
	base := startedTokenServer(t, pool)

	t.Run("the token lists its user's tokens and no secret", func(t *testing.T) {
		r := as(t, aliceToken).do(http.MethodPost, base+"/my/search", `{}`)
		wantStatus(t, "my search", r, http.StatusOK)
		items, _ := r.body["items"].([]any)
		if len(items) != 1 {
			t.Fatalf("items = %v, want only the token of alice", items)
		}
		item, _ := items[0].(map[string]any)
		if item["user_id"] != alice.String() || item["name"] != "ci" || item["kind"] != "personal" {
			t.Errorf("item = %v", item)
		}
		for key := range item {
			if strings.Contains(key, "hash") || strings.Contains(key, "token") || strings.Contains(key, "secret") {
				t.Errorf("the item has the field %q", key)
			}
		}
		if _, ok := item["last_used_at"]; !ok {
			t.Errorf("item = %v, want last_used_at", item)
		}
	})
	t.Run("an administrator lists every token", func(t *testing.T) {
		r := as(t, aliceToken).do(http.MethodPost, base+"/search", `{}`)
		wantStatus(t, "admin search", r, http.StatusOK)
		if total, _ := r.body["total_count"].(float64); total != 2 {
			t.Errorf("total_count = %v, want both tokens of %s and %s", r.body["total_count"], alice, bob)
		}
	})
	t.Run("a token that is not valid is refused", func(t *testing.T) {
		for name, token := range map[string]string{
			"none":      "",
			"malformed": "bai_personal_x",
			"jwt":       "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.c2ln",
			"checksum":  aliceToken[:len(aliceToken)-1] + flip(aliceToken[len(aliceToken)-1]),
		} {
			wantStatus(t, name, as(t, token).do(http.MethodPost, base+"/my/search", `{}`), http.StatusUnauthorized)
		}
	})
}

func flip(c byte) string {
	if c == '0' {
		return "1"
	}
	return "0"
}

func TestAnExpiredRevokedOrInactiveTokenIsRefused(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	insertSuperadmin(t, pool, "tok-state")
	token := issueToken(t, pool, "--user", "tok-state@example.com", "--name", "state")
	other := issueToken(t, pool, "--user", "tok-state@example.com", "--name", "other")
	base := startedTokenServer(t, pool)
	wantStatus(t, "before", as(t, token).do(http.MethodPost, base+"/my/search", `{}`), http.StatusOK)

	var id string
	items := as(t, token).do(http.MethodPost, base+"/my/search", `{"filter":{"name":{"equals":"other"}}}`)
	if list, _ := items.body["items"].([]any); len(list) == 1 {
		id, _ = list[0].(map[string]any)["id"].(string)
	}
	if id == "" {
		t.Fatalf("no id of the other token in %v", items.body)
	}

	t.Run("revoked", func(t *testing.T) {
		wantStatus(t, "revoke", as(t, token).do(http.MethodPost, base+"/"+id+"/revoke", ""), http.StatusOK)
		wantStatus(t, "after the revoke", as(t, other).do(http.MethodPost, base+"/my/search", `{}`), http.StatusUnauthorized)
		wantStatus(t, "the other token", as(t, token).do(http.MethodPost, base+"/my/search", `{}`), http.StatusOK)
	})
	t.Run("expired", func(t *testing.T) {
		if _, err := pool.Exec(t.Context(), `UPDATE user_tokens SET created_at = now() - interval '2 days', expires_at = now() - interval '1 day' WHERE name = 'state'`); err != nil {
			t.Fatal(err)
		}
		wantStatus(t, "expired", as(t, token).do(http.MethodPost, base+"/my/search", `{}`), http.StatusUnauthorized)
	})
	t.Run("inactive user", func(t *testing.T) {
		fresh := issueToken(t, pool, "--user", "tok-state@example.com", "--name", "fresh")
		wantStatus(t, "active", as(t, fresh).do(http.MethodPost, base+"/my/search", `{}`), http.StatusOK)
		if _, err := pool.Exec(t.Context(), `UPDATE users SET is_active = false WHERE email = 'tok-state@example.com'`); err != nil {
			t.Fatal(err)
		}
		wantStatus(t, "inactive", as(t, fresh).do(http.MethodPost, base+"/my/search", `{}`), http.StatusUnauthorized)
	})
}

func TestTokenIssueChecksItsInput(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	insertSuperadmin(t, pool, "tok-input")
	for name, args := range map[string][]string{
		"no user":        {"--name", "x"},
		"no name":        {"--user", "tok-input@example.com"},
		"unknown user":   {"--user", "nobody@example.com", "--name", "x"},
		"over a year":    {"--user", "tok-input@example.com", "--name", "x", "--expires", "366d"},
		"bad expires":    {"--user", "tok-input@example.com", "--name", "x", "--expires", "soon"},
		"zero expires":   {"--user", "tok-input@example.com", "--name", "x", "--expires", "0d"},
		"unknown option": {"--user", "tok-input@example.com", "--name", "x", "--kind", "cli"},
	} {
		var out, errOut bytes.Buffer
		if code := app.RunToken(t.Context(), tokenArgs(t, pool, args...), app.Streams{Getenv: noEnv, Stdout: &out, Stderr: &errOut}); code == 0 || out.Len() != 0 {
			t.Errorf("%s: code = %d, stdout %q, want a failure that prints no token", name, code, out.String())
		}
	}
	var out, errOut bytes.Buffer
	if code := app.RunToken(t.Context(), []string{"revoke"}, app.Streams{Getenv: noEnv, Stdout: &out, Stderr: &errOut}); code != 2 || !strings.Contains(errOut.String(), "usage: manager token issue") {
		t.Errorf("an unknown subcommand = %d, %q", code, errOut.String())
	}
	token := issueToken(t, pool, "--user", "tok-input@example.com", "--name", "year", "--expires", "365d")
	if token == "" {
		t.Fatal("no token for a year")
	}
}

func TestMigrateUpAppliesEveryMigrationOnce(t *testing.T) {
	t.Parallel()
	pool := dbtest.NewEmpty(t)
	args := []string{"up", "--postgres-url", dbtest.URL(t, pool)}
	var out, errOut bytes.Buffer
	if code := app.RunMigrate(t.Context(), args, app.Streams{Getenv: noEnv, Stdout: &out, Stderr: &errOut}); code != 0 {
		t.Fatalf("migrate up = %d, stderr %q", code, errOut.String())
	}
	if !strings.Contains(out.String(), "applied 0001_initial_schema.sql") || !strings.Contains(out.String(), "0062_user_tokens.sql") {
		t.Fatalf("stdout = %q, want the applied files", out.String())
	}
	var tables int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public' AND table_name IN ('users', 'user_tokens')`).Scan(&tables); err != nil || tables != 2 {
		t.Fatalf("tables = %d, %v, want users and user_tokens", tables, err)
	}
	var versions int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM public.goose_db_version`).Scan(&versions); err != nil {
		t.Fatal(err)
	}

	out.Reset()
	errOut.Reset()
	if code := app.RunMigrate(t.Context(), args, app.Streams{Getenv: noEnv, Stdout: &out, Stderr: &errOut}); code != 0 {
		t.Fatalf("second migrate up = %d, stderr %q", code, errOut.String())
	}
	if strings.TrimSpace(out.String()) != "no migration to apply" {
		t.Errorf("second run stdout = %q, want nothing to apply", out.String())
	}
	var again int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM public.goose_db_version`).Scan(&again); err != nil || again != versions {
		t.Errorf("versions after the second run = %d, %v, want %d", again, err, versions)
	}
}

func TestMigrateRejectsAMissingSubcommandAndTheMissingDatabase(t *testing.T) {
	t.Parallel()
	var out, errOut bytes.Buffer
	if code := app.RunMigrate(t.Context(), []string{"down"}, app.Streams{Getenv: noEnv, Stdout: &out, Stderr: &errOut}); code != 2 || !strings.Contains(errOut.String(), "usage: manager migrate up") {
		t.Errorf("down = %d, %q", code, errOut.String())
	}
	errOut.Reset()
	if code := app.RunMigrate(t.Context(), []string{"up"}, app.Streams{Getenv: noEnv, Stdout: &out, Stderr: &errOut}); code != 2 {
		t.Errorf("up without a database = %d, %q", code, errOut.String())
	}
}

// grantSelf gives the user the node of its own and a role of its own scope that reads and updates
// the user, as a user of the production roles holds on itself.
func grantSelf(t *testing.T, pool *pgxpool.Pool, user uuid.UUID) {
	t.Helper()
	addUserNode(t, pool, user)
	grantOn(t, pool, user, user)
}

// addUserNode adds the permission graph node of the user, which owns and governs itself.
func addUserNode(t *testing.T, pool *pgxpool.Pool, user uuid.UUID) {
	t.Helper()
	ctx := t.Context()
	var node uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO virtual_entities (entity_type, entity_id) VALUES ('user', $1::uuid) RETURNING id`, user).Scan(&node); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		`INSERT INTO entity_memberships (virtual_entity_id, member_entity_id, capped) VALUES ($1, $1, false)`,
		`INSERT INTO scope_bindings (virtual_entity_id, scope_entity_id, permission_cap) VALUES ($1, $1, NULL)`,
	} {
		if _, err := pool.Exec(ctx, sql, node); err != nil {
			t.Fatal(err)
		}
	}
}

// grantOn gives actor a role of the scope of target that reads and updates the user type.
func grantOn(t *testing.T, pool *pgxpool.Pool, actor, target uuid.UUID) {
	t.Helper()
	ctx := t.Context()
	var role uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO roles (name, source, state, scope_type, scope_id) VALUES ('grant-'||gen_random_uuid()::text, 'custom', 'ready', 'user', $1::uuid) RETURNING id`, target).Scan(&role); err != nil {
		t.Fatal(err)
	}
	for _, bit := range []int{1, 2} {
		if _, err := pool.Exec(ctx, `INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, 'user', $2, true)`, role, bit); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, actor, role); err != nil {
		t.Fatal(err)
	}
}

// A user and a user with the role of an administrator read the tokens of their own, and neither reads all
// tokens or revokes the token of another user, a superadmin included.
func TestTheTokensOfAUserOrAnAdminStayWithTheirOwner(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	root := insertSuperadmin(t, pool, "tok-root")
	plain := insertUserWithRole(t, pool, "tok-plain", "user")
	admin := insertUserWithRole(t, pool, "tok-admin", "user")
	grantSelf(t, pool, plain)
	grantSelf(t, pool, admin)
	addUserNode(t, pool, root)
	rootToken := issueToken(t, pool, "--user", "tok-root@example.com", "--name", "root")
	plainToken := issueToken(t, pool, "--user", "tok-plain@example.com", "--name", "plain")
	adminToken := issueToken(t, pool, "--user", "tok-admin@example.com", "--name", "admin")
	base := startedTokenServer(t, pool)

	idOf := func(token string) string {
		r := as(t, token).do(http.MethodPost, base+"/my/search", `{}`)
		wantStatus(t, "my search", r, http.StatusOK)
		items, _ := r.body["items"].([]any)
		if len(items) != 1 {
			t.Fatalf("items = %v, want only the own token", items)
		}
		id, _ := items[0].(map[string]any)["id"].(string)
		return id
	}
	rootID, plainID := idOf(rootToken), idOf(plainToken)
	for name, token := range map[string]string{"user": plainToken, "admin": adminToken} {
		wantStatus(t, name+" admin search", as(t, token).do(http.MethodPost, base+"/search", `{}`), http.StatusForbidden)
		// A user with no permission on the owner does not learn that the token exists: 400.
		wantStatus(t, name+" revokes the token of the superadmin", as(t, token).do(http.MethodPost, base+"/"+rootID+"/revoke", ""), http.StatusBadRequest)
	}
	wantStatus(t, "the admin revokes the token of the user", as(t, adminToken).do(http.MethodPost, base+"/"+plainID+"/revoke", ""), http.StatusBadRequest)
	// With the update permission on the superadmin the admin is still refused: 403.
	grantOn(t, pool, admin, root)
	wantStatus(t, "the admin with the permission revokes the token of the superadmin", as(t, adminToken).do(http.MethodPost, base+"/"+rootID+"/revoke", ""), http.StatusForbidden)
	wantStatus(t, "the user token still works", as(t, plainToken).do(http.MethodPost, base+"/my/search", `{}`), http.StatusOK)
	wantStatus(t, "the superadmin token still works", as(t, rootToken).do(http.MethodPost, base+"/my/search", `{}`), http.StatusOK)
	wantStatus(t, "the user revokes its own token", as(t, plainToken).do(http.MethodPost, base+"/"+plainID+"/revoke", ""), http.StatusOK)
	wantStatus(t, "the revoked token", as(t, plainToken).do(http.MethodPost, base+"/my/search", `{}`), http.StatusUnauthorized)
}
