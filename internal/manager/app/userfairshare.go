package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	userfairsharesrest "github.com/lablup/backend.ai/internal/api/rest/userfairshares"
	"github.com/lablup/backend.ai/internal/api/validate"
	fairsharestore "github.com/lablup/backend.ai/internal/store/api/fairshare"
)

// userFairShareSlot is the slot of the UserFairShare (REST tag userfairshares). Its store is
// part of the store the domainFairShareSlot builds.
type userFairShareSlot struct {
	emptySlot
	store *fairsharestore.Store
}

func (s *userFairShareSlot) build(d storeDeps) error {
	domains, err := slotOf[*domainFairShareSlot](d)
	if err != nil {
		return err
	}
	s.store = domains.store
	return nil
}

func (s *userFairShareSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	userfairsharesrest.Mount(mux, baseURL, s.store.Users(), v)
}

func (s *userFairShareSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the user fair share store is not built")
	}
	r.UseUserFairShares(s.store.Users())
	return nil
}
