package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	domainusagebucketsrest "github.com/lablup/backend.ai/internal/api/rest/domainusagebuckets"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/usagebucket"
	usagebucketstore "github.com/lablup/backend.ai/internal/store/api/usagebucket"
)

// domainUsageBucketSlot is the slot of the DomainUsageBucket (REST tag domainusagebuckets).
type domainUsageBucketSlot struct {
	emptySlot
	store *usagebucketstore.Store
}

func (s *domainUsageBucketSlot) build(d storeDeps) error {
	store, err := usagebucketstore.New(usagebucket.KindDomain, usagebucketstore.Deps{Pools: d.pools, Gate: d.gate, Positions: d.positions})
	if err != nil {
		return err
	}
	s.store = store
	return nil
}

func (s *domainUsageBucketSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	domainusagebucketsrest.Mount(mux, baseURL, s.store, v)
}

func (s *domainUsageBucketSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the domain usage bucket store is not built")
	}
	r.UseDomainUsageBuckets(s.store)
	return nil
}
