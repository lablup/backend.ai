package managerrest_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	managerrest "github.com/lablup/backend.ai/internal/api/rest/manager"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/buildinfo"
)

func TestGetManagerVersion(t *testing.T) {
	mux := http.NewServeMux()
	managerrest.Mount(mux, "/api", buildinfo.Info{Version: "v2-1.2.3", Commit: "abc123"}, validate.New())
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v2/manager/version", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body)
	}
	var got map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["version"] != "v2-1.2.3" || got["commit"] != "abc123" || len(got) != 2 {
		t.Fatalf("body = %v, want version v2-1.2.3 and commit abc123", got)
	}
}
