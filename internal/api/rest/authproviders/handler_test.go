package authprovidersrest_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	authprovidersrest "github.com/lablup/backend.ai/internal/api/rest/authproviders"
	"github.com/lablup/backend.ai/internal/api/validate"
)

func TestEveryRouteAnswers501UntilTheManagementStoryFillsItIn(t *testing.T) {
	mux := http.NewServeMux()
	authprovidersrest.Mount(mux, "/api", validate.New())
	const id = "0190a0a0-0000-7000-8000-000000000001"
	for _, tc := range []struct {
		name, method, path, body string
	}{
		{"create", http.MethodPost, "/api/v2/auth-providers", `{"slug":"oidc","kind":"oidc","name":"SSO","settings":{}}`},
		{"search", http.MethodPost, "/api/v2/auth-providers/search", `{}`},
		{"partial bulk update", http.MethodPost, "/api/v2/auth-providers/partial-bulk-update", `{"items":[{"id":"` + id + `","input":{"name":"x"}}]}`},
		{"partial bulk purge", http.MethodPost, "/api/v2/auth-providers/partial-bulk-purge", `{"ids":["` + id + `"]}`},
		{"types", http.MethodGet, "/api/v2/auth-providers/types", ""},
		{"enable type", http.MethodPost, "/api/v2/auth-providers/types/oidc/enable", ""},
		{"disable type", http.MethodPost, "/api/v2/auth-providers/types/oidc/disable", ""},
		{"get", http.MethodGet, "/api/v2/auth-providers/" + id, ""},
		{"update", http.MethodPatch, "/api/v2/auth-providers/" + id, `{"name":"x"}`},
		{"purge", http.MethodPost, "/api/v2/auth-providers/" + id + "/purge", ""},
		{"test", http.MethodPost, "/api/v2/auth-providers/" + id + "/test", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			if tc.body != "" {
				req.Header.Set("Content-Type", "application/json")
			}
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			if rec.Code != http.StatusNotImplemented {
				t.Fatalf("status = %d, want 501: %s", rec.Code, rec.Body)
			}
			var got struct {
				ErrorCode string `json:"error_code"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatalf("the body is not a problem: %v: %s", err, rec.Body)
			}
			if !strings.HasPrefix(got.ErrorCode, "auth-provider_") || !strings.HasSuffix(got.ErrorCode, "_not-implemented") {
				t.Errorf("error_code = %q, want auth-provider_<operation>_not-implemented", got.ErrorCode)
			}
		})
	}
}
