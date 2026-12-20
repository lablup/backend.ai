package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	projectfairsharesrest "github.com/lablup/backend.ai/internal/api/rest/projectfairshares"
	"github.com/lablup/backend.ai/internal/api/validate"
	fairsharestore "github.com/lablup/backend.ai/internal/store/api/fairshare"
)

// projectFairShareSlot is the slot of the ProjectFairShare (REST tag projectfairshares). Its
// store is part of the store the domainFairShareSlot builds.
type projectFairShareSlot struct {
	emptySlot
	store *fairsharestore.Store
}

func (s *projectFairShareSlot) build(d storeDeps) error {
	domains, err := slotOf[*domainFairShareSlot](d)
	if err != nil {
		return err
	}
	s.store = domains.store
	return nil
}

func (s *projectFairShareSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	projectfairsharesrest.Mount(mux, baseURL, s.store.Projects(), v)
}

func (s *projectFairShareSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the project fair share store is not built")
	}
	r.UseProjectFairShares(s.store.Projects())
	return nil
}
