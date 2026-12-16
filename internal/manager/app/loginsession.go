package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	loginsessionsrest "github.com/lablup/backend.ai/internal/api/rest/loginsessions"
	usersrest "github.com/lablup/backend.ai/internal/api/rest/users"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	loginsessionstore "github.com/lablup/backend.ai/internal/store/api/loginsession"
)

// loginSessionSlot is the slot of the LoginSession (REST tag loginsessions).
type loginSessionSlot struct {
	emptySlot
	store *loginsessionstore.Store
	// users unblocks the login the tag answers with a user.
	users *userSlot
}

func (s *loginSessionSlot) build(d storeDeps) error {
	store, err := loginsessionstore.New(loginsessionstore.Deps{Pools: d.pools, Gate: d.gate, Audit: audit.New(), Positions: d.positions})
	if err != nil {
		return err
	}
	s.store = store
	users, err := slotOf[*userSlot](d)
	if err != nil {
		return err
	}
	s.users = users
	return nil
}

func (s *loginSessionSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	renderer := usersrest.NewRenderer(usersrest.Stores{Ops: s.users.store, Storage: s.users.storage.store})
	loginsessionsrest.Mount(mux, baseURL, loginsessionsrest.Stores{Ops: s.store, Users: s.users.store, Renderer: renderer}, v)
}

func (s *loginSessionSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the login session store is not built")
	}
	r.UseLoginSessions(s.store)
	return nil
}
