package datasourcesrest_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	datasourcesrest "github.com/lablup/backend.ai/internal/api/rest/datasources"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/datasourceplugin/datasourceplugintest"
	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/store/api/datasource/datasourcestoretest"
)

func TestTheRESTDataSourceOperations(t *testing.T) {
	e := datasourcestoretest.New(t, migrationtest.New(t), datasourceplugintest.Kinds(t))
	mux := http.NewServeMux()
	datasourcesrest.Mount(mux, "/api", e.Store, validate.New())
	do := func(ctx context.Context, method, path, body string, status int) map[string]any {
		t.Helper()
		req := httptest.NewRequestWithContext(ctx, method, "/api/v2/data-sources"+path, strings.NewReader(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("%s %s = %d, want %d, body %s", method, path, rec.Code, status, rec.Body)
		}
		if strings.Contains(rec.Body.String(), "pa55word") {
			t.Fatalf("the response holds the secret: %s", rec.Body)
		}
		out := map[string]any{}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	const create = `{"name":"a","signal":"metric","kind":"prometheus","config":{"query_url":"http://prometheus:9090"},"secret":{"username":"reader","password":"pa55word"}}`
	v := do(e.Admin, http.MethodPost, "", create, http.StatusCreated)
	id, _ := v["id"].(string)
	if v["has_secret"] != true || v["is_default"] != false {
		t.Fatalf("created = %v", v)
	}
	bad := do(e.Admin, http.MethodPost, "", `{"name":"b","signal":"metric","kind":"tape","config":{}}`, http.StatusBadRequest)
	if b, _ := json.Marshal(bad); !strings.Contains(string(b), `"field":"kind"`) {
		t.Errorf("error = %s, want the field kind", b)
	}
	bad = do(e.Admin, http.MethodPost, "", `{"name":"b","signal":"metric","kind":"prometheus","config":{"query_url":"http://u:pa55word@x"}}`, http.StatusBadRequest)
	if b, _ := json.Marshal(bad); !strings.Contains(string(b), `"field":"config.query_url"`) {
		t.Errorf("error = %s, want the field config.query_url", b)
	}
	bad = do(e.Admin, http.MethodPatch, "/"+id, `{"secret":{"token":"pa55word"}}`, http.StatusBadRequest)
	if b, _ := json.Marshal(bad); !strings.Contains(string(b), `"field":"secret`) {
		t.Errorf("error = %s, want a secret field", b)
	}
	if got := do(e.Admin, http.MethodPatch, "/"+id, `{"name":"renamed"}`, http.StatusOK); got["has_secret"] != true {
		t.Errorf("an update with no secret = %v, want it kept", got)
	}
	if got := do(e.Admin, http.MethodPatch, "/"+id, `{"secret":null}`, http.StatusOK); got["has_secret"] != false {
		t.Errorf("a null secret = %v, want none", got)
	}

	agent := e.Agent(t).UUID().String()
	pair := `{"data_source_id":"` + id + `","agent_id":"` + agent + `"}`
	do(e.User, http.MethodPost, "/agents/link", pair, http.StatusForbidden)
	do(e.Admin, http.MethodPost, "/agents/link", pair, http.StatusOK)
	got := do(e.Monitor, http.MethodGet, "/"+id, "", http.StatusOK)
	if got["name"] != "renamed" {
		t.Errorf("get = %v", got)
	}
	page := do(e.Admin, http.MethodPost, "/agents/search", `{"filter":{"data_source_id":{"equals":"`+id+`"}}}`, http.StatusOK)
	if items, _ := page["items"].([]any); len(items) != 1 || items[0].(map[string]any)["agent_id"] != agent {
		t.Errorf("agents = %v", page)
	}
	found := do(e.Admin, http.MethodPost, "/search", `{"filter":{"signal":{"equals":"metric"},"is_default":false},"order_by":[{"name":"asc"}]}`, http.StatusOK)
	if found["total_count"] != float64(1) {
		t.Errorf("search = %v", found)
	}

	// Any signed-in user reads the id, the name, the signal and the default, and no setting.
	public := do(e.User, http.MethodPost, "/public/search", `{"filter":{"signal":{"equals":"metric"}}}`, http.StatusOK)
	items, _ := public["items"].([]any)
	if len(items) != 1 || len(items[0].(map[string]any)) != 4 || items[0].(map[string]any)["name"] != "renamed" {
		t.Errorf("public search = %v", public)
	}
	do(e.User, http.MethodPost, "", create, http.StatusForbidden)
	do(e.User, http.MethodGet, "/"+id, "", http.StatusForbidden)
	do(e.User, http.MethodPatch, "/"+id, `{"name":"x"}`, http.StatusForbidden)
	do(e.User, http.MethodPost, "/"+id+"/purge", "", http.StatusForbidden)
	do(e.Admin, http.MethodPost, "/"+id+"/purge", "", http.StatusConflict)
	do(e.Admin, http.MethodPost, "/agents/unlink", pair, http.StatusOK)
	missing := `{"data_source_id":"` + uuid.Must(uuid.NewV7()).String() + `","agent_id":"` + agent + `"}`
	check := func(name, path, body string) {
		t.Helper()
		got := do(e.Admin, http.MethodPost, path, body, http.StatusOK)
		successes, _ := got["successes"].([]any)
		failed, _ := got["failed"].([]any)
		if len(successes) != 1 || len(failed) != 1 || failed[0].(map[string]any)["message"] == "" {
			t.Errorf("%s = %v, want one success and one failure with the reason", name, got)
		}
	}
	check("partial bulk link", "/agents/partial-bulk-link", `{"items":[`+missing+`,`+pair+`]}`)
	check("partial bulk unlink", "/agents/partial-bulk-unlink", `{"items":[`+missing+`,`+pair+`]}`)
	do(e.Admin, http.MethodPost, "/"+id+"/purge", "", http.StatusOK)
}
