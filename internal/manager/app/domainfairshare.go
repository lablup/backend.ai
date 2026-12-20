package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	domainfairsharesrest "github.com/lablup/backend.ai/internal/api/rest/domainfairshares"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	fairsharestore "github.com/lablup/backend.ai/internal/store/api/fairshare"
)

// domainFairShareSlot is the slot of the DomainFairShare (REST tag domainfairshares). It builds
// the store of the three kinds of fair share, and the slots of the project and user fair share
// read it.
type domainFairShareSlot struct {
	emptySlot
	store *fairsharestore.Store
}

func (s *domainFairShareSlot) build(d storeDeps) error {
	store, err := fairsharestore.New(fairsharestore.Deps{
		Pools:     d.pools,
		Gate:      d.gate,
		Audit:     audit.New(),
		Positions: d.positions,
	})
	if err != nil {
		return err
	}
	s.store = store
	return nil
}

func (s *domainFairShareSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	domainfairsharesrest.Mount(mux, baseURL, s.store.Domains(), v)
}

func (s *domainFairShareSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the domain fair share store is not built")
	}
	r.UseDomainFairShares(s.store.Domains())
	return nil
}
