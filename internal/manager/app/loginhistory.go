package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	loginhistoryrest "github.com/lablup/backend.ai/internal/api/rest/loginhistory"
	"github.com/lablup/backend.ai/internal/api/validate"
	loginhistorystore "github.com/lablup/backend.ai/internal/store/api/loginhistory"
)

// loginHistorySlot is the slot of the LoginHistory (REST tag loginhistory).
type loginHistorySlot struct {
	emptySlot
	store *loginhistorystore.Store
}

func (s *loginHistorySlot) build(d storeDeps) error {
	store, err := loginhistorystore.New(loginhistorystore.Deps{Pools: d.pools, Gate: d.gate, Positions: d.positions})
	if err != nil {
		return err
	}
	s.store = store
	return nil
}

func (s *loginHistorySlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	loginhistoryrest.Mount(mux, baseURL, s.store, v)
}

func (s *loginHistorySlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the login history store is not built")
	}
	r.UseLoginHistories(s.store)
	return nil
}
