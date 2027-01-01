package app_test

import (
	"crypto/rand"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	authrest "github.com/lablup/backend.ai/internal/api/rest/auth"
	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/domain/login"
)

// sessionReply is the answer to a request of a login session.
type sessionReply struct {
	status int
	body   string
	header http.Header
}

// The key is revealed over REST and GraphQL to a login session of the owner and not to a token.
// No answer but the successful one, no log and no audit record holds the key.
func TestRevealChatConnectionAPIKeyOverRESTAndGraphQL(t *testing.T) {
	logs := newLogBuffer()
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.Level(-8)})))
	t.Cleanup(func() { slog.SetDefault(previous) })

	pool := migrationtest.New(t)
	user := insertSuperadmin(t, pool, "reveal-alice")
	token := as(t, issueToken(t, pool, "--user", "reveal-alice@example.com", "--name", "a"))
	secret, err := login.NewSecret(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []struct {
		sql  string
		args []any
	}{
		{`UPDATE users SET email_verified = true WHERE id = $1`, []any{user}},
		{`INSERT INTO login_sessions (user_id, token_hash, expires_at) VALUES ($1, $2, now() + interval '30 days')`, []any{user, secret.Hash}},
	} {
		if _, err := pool.Exec(t.Context(), statement.sql, statement.args...); err != nil {
			t.Fatal(err)
		}
	}
	base := startedEncryptingServer(t, pool)
	rest, gqlURL := base+"/v2/chat-connections", base+"/admin/gql"
	const key = "HIDDEN-KEY-value"
	created := token.do(http.MethodPost, rest+"/my", `{"name":"one","base_url":"https://llm.example.com","api_key":"`+key+`"}`)
	wantStatus(t, "create", created, http.StatusCreated)
	id, _ := created.body["id"].(string)
	keyless := token.do(http.MethodPost, rest+"/my", `{"name":"keyless","base_url":"https://llm.example.com"}`)
	wantStatus(t, "create with no key", keyless, http.StatusCreated)
	keylessID, _ := keyless.body["id"].(string)
	revealMutation := func(id string) string {
		return `{"query":"mutation { revealChatConnectionApiKey(id: \"` + id + `\") { apiKey } }"}`
	}
	mutation := revealMutation(id)

	session := func(url, body string) sessionReply {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: authrest.SessionCookieName, Value: secret.Value})
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		raw, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		return sessionReply{status: res.StatusCode, body: string(raw), header: res.Header}
	}

	got := session(rest+"/"+id+"/reveal-api-key", "")
	if got.status != http.StatusOK || !strings.Contains(got.body, `"api_key":"`+key+`"`) || got.header.Get("Cache-Control") != "no-store" {
		t.Fatalf("REST reveal = %+v", got)
	}
	if got = session(gqlURL, mutation); got.status != http.StatusOK || !strings.Contains(got.body, `"apiKey":"`+key+`"`) {
		t.Fatalf("GraphQL reveal = %+v", got)
	}

	// With no stored key the field is there and null.
	got = session(rest+"/"+keylessID+"/reveal-api-key", "")
	if got.status != http.StatusOK || strings.TrimSpace(got.body) != `{"api_key":null}` {
		t.Errorf("REST reveal with no key = %+v", got)
	}
	got = session(gqlURL, revealMutation(keylessID))
	if got.status != http.StatusOK || !strings.Contains(got.body, `"apiKey":null`) || strings.Contains(got.body, "errors") {
		t.Errorf("GraphQL reveal with no key = %+v", got)
	}

	refusals := []any{}
	r := token.do(http.MethodPost, rest+"/"+id+"/reveal-api-key", "")
	wantStatus(t, "reveal with a token", r, http.StatusForbidden)
	refusals = append(refusals, r.body)
	r = token.do(http.MethodPost, gqlURL, mutation)
	if r.body["errors"] == nil {
		t.Errorf("GraphQL reveal with a token = %v", r.body)
	}
	refusals = append(refusals, r.body)

	if _, err := pool.Exec(t.Context(), `UPDATE chat_connections SET api_key = 'bai-enc:1:config:v1:AAAA:AAAA:Q0lQSEVS' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	restFailure := session(rest+"/"+id+"/reveal-api-key", "").body
	gqlFailure := session(gqlURL, mutation).body
	for _, body := range []string{restFailure, gqlFailure} {
		if strings.Contains(body, "bai-enc:") {
			t.Errorf("a decrypt failure answers %s", body)
		}
		refusals = append(refusals, body)
	}

	for what, text := range map[string]string{"the log": logs.String(), "an answer": fmt.Sprint(refusals)} {
		if strings.Contains(text, key) || strings.Contains(text, "Q0lQSEVS") {
			t.Errorf("%s holds the key: %s", what, text)
		}
	}
	var records, leaked int
	if err := pool.QueryRow(t.Context(), `SELECT count(*), count(*) FILTER (WHERE a::text LIKE '%' || $1 || '%' OR a::text LIKE '%Q0lQSEVS%')
		FROM audit_logs a WHERE action_name = 'reveal_chat_connection_api_key'`, key).Scan(&records, &leaked); err != nil {
		t.Fatal(err)
	}
	if records != 8 || leaked != 0 {
		t.Errorf("audit records = %d, with the key = %d; want 8 and 0", records, leaked)
	}
}
