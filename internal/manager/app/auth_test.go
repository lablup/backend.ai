package app

import (
	"testing"

	authrest "github.com/lablup/backend.ai/internal/api/rest/auth"
)

// The login-start cookie is narrowed to the auth API, which the manager mounts below apiPrefix.
func TestTheStartCookiePathIsTheAuthAPIPath(t *testing.T) {
	t.Parallel()
	if want := apiPrefix + "/v2/auth"; authrest.StartCookiePath != want {
		t.Fatalf("StartCookiePath = %q, want %q", authrest.StartCookiePath, want)
	}
}
