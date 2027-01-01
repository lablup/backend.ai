package app_test

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/manager/app"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
)

// startedEncryptingServer is startedTokenServer with a secret encryption key. It returns the base
// URL of the API.
func startedEncryptingServer(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	c, err := app.Options{
		ListenAddr: "127.0.0.1:0", Postgres: db.Options{URL: dbtest.URL(t, pool)},
		SecretEncryption: secretcol.Config{
			WriteProviderType: secret.ProviderConfig,
			ConfigProvider: &secret.ConfigProviderOptions{
				ActiveKeyID: "v1",
				Keys:        map[string]string{"v1": base64.StdEncoding.EncodeToString(make([]byte, secret.KeySize))},
			},
		},
	}.Complete()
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
	return "http://" + s.Addr().String() + app.APIPrefix
}

// A connection saved over one API is read over the other, its answers say hasApiKey only, and a
// superadmin does not read the connection of another user.
func TestChatConnectionsOverRESTAndGraphQL(t *testing.T) {
	pool := migrationtest.New(t)
	insertSuperadmin(t, pool, "chat-alice")
	insertSuperadmin(t, pool, "chat-bob")
	alice := as(t, issueToken(t, pool, "--user", "chat-alice@example.com", "--name", "a"))
	bob := as(t, issueToken(t, pool, "--user", "chat-bob@example.com", "--name", "b"))
	base := startedEncryptingServer(t, pool)
	rest, gqlURL := base+"/v2/chat-connections", base+"/admin/gql"
	const key = "HIDDEN-KEY-value"
	var answers []any

	r := alice.do(http.MethodPost, rest+"/my", `{"name":"rest","base_url":"https://llm.example.com/v1/","api_key":"`+key+`"}`)
	wantStatus(t, "create", r, http.StatusCreated)
	id, _ := r.body["id"].(string)
	if r.body["has_api_key"] != true || r.body["base_url"] != "https://llm.example.com/v1" {
		t.Fatalf("create = %v", r.body)
	}
	answers = append(answers, r.body)
	wantStatus(t, "a used name", alice.do(http.MethodPost, rest+"/my", `{"name":"rest","base_url":"https://llm.example.com"}`), http.StatusConflict)
	wantStatus(t, "user information", alice.do(http.MethodPost, rest+"/my", `{"name":"x","base_url":"https://u:p@llm.example.com"}`), http.StatusBadRequest)

	query := func(c client, q string) map[string]any {
		t.Helper()
		body, err := json.Marshal(map[string]any{"query": q})
		if err != nil {
			t.Fatal(err)
		}
		r := c.do(http.MethodPost, gqlURL, string(body))
		wantStatus(t, "graphql", r, http.StatusOK)
		answers = append(answers, r.body)
		return r.body
	}
	const fields = `{ fieldId name baseUrl hasApiKey model }`
	res := query(alice, `mutation { createMyChatConnection(input: {name: "gql", baseUrl: "http://127.0.0.1:8000", apiKey: "`+key+`", model: "m"}) `+fields+` }`)
	if res["errors"] != nil {
		t.Fatalf("createMyChatConnection = %v", res)
	}
	res = query(alice, `{ chatConnection(id: "`+id+`") `+fields+` myChatConnections(orderBy: [{name: ASC}]) { totalCount items `+fields+` } }`)
	data, _ := res["data"].(map[string]any)
	page, _ := data["myChatConnections"].(map[string]any)
	if res["errors"] != nil || data["chatConnection"] == nil || page["totalCount"] != float64(2) {
		t.Fatalf("queries = %v", res)
	}

	r = alice.do(http.MethodGet, rest+"/"+id, "")
	wantStatus(t, "get", r, http.StatusOK)
	answers = append(answers, r.body)
	r = alice.do(http.MethodPost, rest+"/my/search", `{}`)
	wantStatus(t, "search", r, http.StatusOK)
	if r.body["total_count"] != float64(2) {
		t.Fatalf("search = %v", r.body)
	}
	answers = append(answers, r.body)

	wantStatus(t, "get of another user", bob.do(http.MethodGet, rest+"/"+id, ""), http.StatusNotFound)
	r = bob.do(http.MethodPost, rest+"/my/search", `{}`)
	wantStatus(t, "search of another user", r, http.StatusOK)
	if r.body["total_count"] != float64(0) {
		t.Errorf("search of another user = %v", r.body)
	}
	if res := query(bob, `{ chatConnection(id: "`+id+`") { name } }`); res["errors"] == nil {
		t.Errorf("chatConnection of another user = %v", res)
	}

	// Another user changes nothing; the owner changes and deletes over both APIs.
	wantStatus(t, "update of another user", bob.do(http.MethodPatch, rest+"/"+id, `{"name":"bob"}`), http.StatusNotFound)
	wantStatus(t, "purge of another user", bob.do(http.MethodPost, rest+"/"+id+"/purge", ""), http.StatusNotFound)
	wantStatus(t, "an address with no api_key", alice.do(http.MethodPatch, rest+"/"+id, `{"base_url":"https://other.example.com"}`), http.StatusBadRequest)
	wantStatus(t, "an empty api_key", alice.do(http.MethodPatch, rest+"/"+id, `{"api_key":""}`), http.StatusBadRequest)
	r = alice.do(http.MethodPatch, rest+"/"+id, `{"base_url":"https://other.example.com","api_key":"`+key+`","model":"m"}`)
	wantStatus(t, "update", r, http.StatusOK)
	if r.body["base_url"] != "https://other.example.com" || r.body["has_api_key"] != true || r.body["model"] != "m" {
		t.Errorf("update = %v", r.body)
	}
	answers = append(answers, r.body)
	res = query(alice, `mutation { updateChatConnection(id: "`+id+`", input: {apiKey: null, model: null}) `+fields+` }`)
	data, _ = res["data"].(map[string]any)
	updated, _ := data["updateChatConnection"].(map[string]any)
	if res["errors"] != nil || updated["hasApiKey"] != false || updated["model"] != nil {
		t.Errorf("updateChatConnection = %v", res)
	}
	res = query(alice, `mutation { purgeChatConnection(id: "`+id+`") `+fields+` }`)
	if res["errors"] != nil {
		t.Errorf("purgeChatConnection = %v", res)
	}
	wantStatus(t, "purge of a purged connection", alice.do(http.MethodPost, rest+"/"+id+"/purge", ""), http.StatusNotFound)

	raw, err := json.Marshal(answers)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{key, "bai-enc:", `"api_key"`, `"apiKey"`} {
		if strings.Contains(string(raw), s) {
			t.Errorf("an answer holds %q: %s", s, raw)
		}
	}
	var leaked int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM chat_connections WHERE api_key IS NOT NULL AND api_key NOT LIKE 'bai-enc:%'`).Scan(&leaked); err != nil {
		t.Fatal(err)
	}
	if leaked != 0 {
		t.Errorf("%d rows hold a key that is not encrypted", leaked)
	}
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM audit_logs a WHERE a::text LIKE '%' || $1 || '%' OR a::text LIKE '%bai-enc:%'`, key).Scan(&leaked); err != nil {
		t.Fatal(err)
	}
	if leaked != 0 {
		t.Errorf("%d audit records hold the key", leaked)
	}
}
