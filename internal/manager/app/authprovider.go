package app

import (
	"net/http"

	authprovidersrest "github.com/lablup/backend.ai/internal/api/rest/authproviders"
	"github.com/lablup/backend.ai/internal/api/validate"
)

// authProviderSlot is the slot of the login method instances (REST tag auth-providers). It holds
// no store yet: the handlers answer 501 until the management Story fills them in. The tag is REST
// only.
type authProviderSlot struct{ emptySlot }

func (*authProviderSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	authprovidersrest.Mount(mux, baseURL, v)
}
