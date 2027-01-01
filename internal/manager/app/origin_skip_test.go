package app

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSkipsOfTheOriginAndJSONChecks(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, method, path string
		origin, json       bool
	}{
		{"start", http.MethodPost, "/api/v2/auth/redirect/sso/start", false, false},
		{"callback GET", http.MethodGet, "/api/v2/auth/redirect/sso/callback", true, true},
		{"callback POST", http.MethodPost, "/api/v2/auth/redirect/sso/callback", true, true},
		{"back-channel logout", http.MethodPost, "/api/v2/auth/redirect/sso/backchannel-logout", true, true},
		{"login", http.MethodPost, "/api/v2/auth/login", false, false},
		{"outside the login", http.MethodPost, "/api/v2/users", false, true},
	} {
		r := httptest.NewRequest(tc.method, tc.path, nil)
		if got := skipsOriginCheck(r); got != tc.origin {
			t.Errorf("%s: skipsOriginCheck = %v, want %v", tc.name, got, tc.origin)
		}
		if got := skipsJSONCheck(r); got != tc.json {
			t.Errorf("%s: skipsJSONCheck = %v, want %v", tc.name, got, tc.json)
		}
	}
}
