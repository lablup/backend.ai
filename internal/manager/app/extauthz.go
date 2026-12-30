package app

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/api/middleware"
	"github.com/lablup/backend.ai/internal/domain/gatewayauth"
	ingressaccesstokenstore "github.com/lablup/backend.ai/internal/store/api/ingressaccesstoken"
)

// extAuthzSlot is the slot of the ext_authz check of the app requests. Its path is outside /api,
// so it mounts no REST tag and newHandler serves it (withExtAuthz).
type extAuthzSlot struct {
	emptySlot
	handler http.Handler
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
	chain := middleware.Chain(middleware.RequestID, middleware.ClientIP(nil))
	s.handler = chain(middleware.NewExtAuthz(middleware.ExtAuthzDeps{
		Store: store, Sessions: logins.store, Roles: users.store, Now: time.Now, SessionIdleLimit: logins.options.SessionIdleLimit,
	}))
	return nil
}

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
