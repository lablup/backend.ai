package app

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/api/middleware"
	authrest "github.com/lablup/backend.ai/internal/api/rest/auth"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/gatewayauth"
	ingressaccesstokenstore "github.com/lablup/backend.ai/internal/store/api/ingressaccesstoken"
)

// appLoginPath is the path of the login check of the apps. It is a page a browser opens, not an
// operation of a REST tag, so no OpenAPI file declares it.
const appLoginPath = apiPrefix + "/v2/auth/app-login"

// extAuthzSlot is the slot of the ext_authz check of the app requests and of the login check of
// the apps. The path of ext_authz is outside /api, so newHandler serves it (withExtAuthz).
type extAuthzSlot struct {
	handler  http.Handler
	appLogin http.Handler
}

func (s *extAuthzSlot) build(d storeDeps) error {
	store, err := ingressaccesstokenstore.New(ingressaccesstokenstore.Deps{Pools: d.pools, Gate: d.gate, Audit: d.audit, Positions: d.positions}, ingressaccesstokenstore.Options{})
	if err != nil {
		return err
	}
	users, err := slotOf[*userTokenSlot](d)
	if err != nil {
		return err
	}
	logins, err := slotOf[*authSlot](d)
	if err != nil {
		return err
	}
	// Without the public address a browser is not sent to the login check.
	var loginCheckURL string
	if d.publicURL != "" {
		loginCheckURL = d.publicURL + appLoginPath
	}
	webUI := d.webDefault
	if webUI == "" {
		webUI = d.publicURL + "/"
	}
	s.appLogin = middleware.NewAppLogin(middleware.AppLoginDeps{
		Store:    store,
		Sessions: middleware.NewSessionAuthenticator(logins.store, authrest.SessionCookieName, time.Now, logins.options.SessionIdleLimit),
		Now:      time.Now, LoginCheckURL: loginCheckURL, WebUIURL: webUI,
	})
	chain := middleware.Chain(middleware.RequestID, middleware.ClientIP(nil))
	s.handler = chain(middleware.NewExtAuthz(middleware.ExtAuthzDeps{
		Store: store, Sessions: logins.store, Roles: users.store, Now: time.Now, SessionIdleLimit: logins.options.SessionIdleLimit,
		LoginCheckURL: loginCheckURL,
	}))
	return nil
}

func (s *extAuthzSlot) mount(mux *http.ServeMux, baseURL string, _ *validate.Validator) {
	mux.Handle("GET "+baseURL+strings.TrimPrefix(appLoginPath, apiPrefix), s.appLogin)
}

// openPaths lists the login check: it authenticates the session cookie itself, so that a browser
// with no session goes to the login.
func (*extAuthzSlot) openPaths() []string { return []string{"GET " + appLoginPath} }

// connect has no GraphQL Ops to give. It fails before the build, as the other slots do.
func (s *extAuthzSlot) connect(*resolver.Resolver) error {
	if s.handler == nil {
		return errors.New("the ext_authz handler is not built")
	}
	return nil
}

// withExtAuthz serves the paths under gatewayauth.AuthPath with the ext_authz handler and every
// other request with next. It splits before any ServeMux: the path is the one of the app, and
// ServeMux would redirect `//` and `..`.
func withExtAuthz(slots []slot, next http.Handler) http.Handler {
	for _, sl := range slots {
		s, ok := sl.(*extAuthzSlot)
		if !ok || s.handler == nil {
			continue
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if rest, found := strings.CutPrefix(r.URL.Path, gatewayauth.AuthPath); found && (rest == "" || rest[0] == '/') {
				s.handler.ServeHTTP(w, r)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
	return next
}
