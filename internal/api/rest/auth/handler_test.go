package authrest_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	authrest "github.com/lablup/backend.ai/internal/api/rest/auth"
	"github.com/lablup/backend.ai/internal/api/validate"
)

func TestEveryRouteAnswers501UntilTheLoginStoriesFillItIn(t *testing.T) {
	mux := http.NewServeMux()
	authrest.Mount(mux, "/api", validate.New())
	const form = "application/x-www-form-urlencoded"
	for _, tc := range []struct {
		name, method, path, contentType, body string
	}{
		{"login options", http.MethodPost, "/api/v2/auth/login-options", "", ""},
		{"discover", http.MethodPost, "/api/v2/auth/discover", "application/json", `{"email":"a@example.com"}`},
		{"login", http.MethodPost, "/api/v2/auth/login", "application/json", `{"slug":"password","username":"a","password":"b"}`},
		{"login continue", http.MethodPost, "/api/v2/auth/login/continue", "application/json", `{"challenge":"c"}`},
		{"login state", http.MethodPost, "/api/v2/auth/login/state", "", ""},
		{"logout", http.MethodPost, "/api/v2/auth/logout", "", ""},
		{"redirect start", http.MethodPost, "/api/v2/auth/redirect/oidc/start", "application/json", `{}`},
		{"callback by GET", http.MethodGet, "/api/v2/auth/redirect/oidc/callback?code=c&state=s&iss=https%3A%2F%2Fidp.example&session_state=x", "", ""},
		{"callback by POST", http.MethodPost, "/api/v2/auth/redirect/saml/callback", form, url.Values{"code": {"c"}, "SAMLart": {"a"}, "iss": {"i"}}.Encode()},
		{"backchannel logout", http.MethodPost, "/api/v2/auth/redirect/oidc/backchannel-logout", form, url.Values{"logout_token": {"t"}}.Encode()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			if tc.contentType != "" {
				req.Header.Set("Content-Type", tc.contentType)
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
			if !strings.HasPrefix(got.ErrorCode, "auth_") || !strings.HasSuffix(got.ErrorCode, "_not-implemented") {
				t.Errorf("error_code = %q, want auth_<operation>_not-implemented", got.ErrorCode)
			}
		})
	}
}
