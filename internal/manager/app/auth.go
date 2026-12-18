package app

import (
	"net/http"

	authrest "github.com/lablup/backend.ai/internal/api/rest/auth"
	"github.com/lablup/backend.ai/internal/api/validate"
)

// authSlot is the slot of the login routes (REST tag auth). It holds no store yet: the handlers
// answer 501 until the login Stories fill them in. The tag is REST only.
type authSlot struct{ emptySlot }

func (*authSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	authrest.Mount(mux, baseURL, v)
}

// openPaths lists the login routes: the caller has no session yet. The callback and the
// back-channel logout are called by the IdP and are verified by the plugin of the instance.
func (*authSlot) openPaths() []string {
	return []string{
		"POST " + apiPrefix + "/v2/auth/discover",
		"POST " + apiPrefix + "/v2/auth/login",
		"POST " + apiPrefix + "/v2/auth/login-options",
		"POST " + apiPrefix + "/v2/auth/login/continue",
		"POST " + apiPrefix + "/v2/auth/login/state",
		"POST " + apiPrefix + "/v2/auth/redirect/{slug}/start",
		"GET " + apiPrefix + "/v2/auth/redirect/{slug}/callback",
		"POST " + apiPrefix + "/v2/auth/redirect/{slug}/callback",
		"POST " + apiPrefix + "/v2/auth/redirect/{slug}/backchannel-logout",
	}
}
