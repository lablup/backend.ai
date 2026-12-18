package app

import (
	"errors"
	"net/http"
	"time"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/api/middleware"
	usertokensrest "github.com/lablup/backend.ai/internal/api/rest/usertokens"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	usertokenstore "github.com/lablup/backend.ai/internal/store/api/usertoken"
)

// userTokenSlot is the slot of the UserToken (REST tag usertokens). Its store is also the token
// source of the bearer authenticator of the server (Server.Start).
type userTokenSlot struct {
	emptySlot
	store *usertokenstore.Store
}

func (s *userTokenSlot) build(d storeDeps) error {
	store, err := usertokenstore.New(usertokenstore.Deps{Pools: d.pools, Gate: d.gate, Audit: audit.New(), Positions: d.positions})
	if err != nil {
		return err
	}
	s.store = store
	return nil
}

func (s *userTokenSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	usertokensrest.Mount(mux, baseURL, s.store, v)
}

// connect has no GraphQL Ops to give: the tag is REST only. It fails before the build, as the
// other slots do.
func (s *userTokenSlot) connect(*resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the user token store is not built")
	}
	return nil
}

// bearerAuthenticator returns the authenticator of the tokens the server issued, over the store of
// the user token slot. now is the clock.
func (st stores) bearerAuthenticator(now func() time.Time, lastUsedInterval time.Duration) (middleware.Authenticator, error) {
	for _, sl := range st.slots {
		if s, ok := sl.(*userTokenSlot); ok && s.store != nil {
			return middleware.NewBearerAuthenticator(s.store, now, lastUsedInterval), nil
		}
	}
	return nil, errors.New("the user token store is not built")
}
