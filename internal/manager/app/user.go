package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	usersrest "github.com/lablup/backend.ai/internal/api/rest/users"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	userstore "github.com/lablup/backend.ai/internal/store/api/user"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// userSlot is the slot of the User (REST tag users).
type userSlot struct {
	emptySlot
	store *userstore.Store
}

func (s *userSlot) build(d storeDeps) error {
	st, err := userstore.New(userstore.Deps{
		Pools:     d.pools,
		Gate:      d.gate,
		Audit:     audit.New(),
		Graph:     graph.New(),
		History:   history.New(),
		Positions: d.positions,
		Wakeup:    d.wake,
		Hasher:    userstore.PBKDF2Hasher{},
	})
	if err != nil {
		return err
	}
	s.store = st
	return nil
}

func (s *userSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	usersrest.Mount(mux, baseURL, s.store, v)
}

func (s *userSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the user store is not built")
	}
	r.UseUsers(s.store)
	return nil
}
