package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	resourceallocationsrest "github.com/lablup/backend.ai/internal/api/rest/resourceallocations"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	resourceallocationstore "github.com/lablup/backend.ai/internal/store/api/resourceallocation"
)

// resourceAllocationSlot is the slot of the ResourceAllocation (REST tag resourceallocations):
// the store of the resource allocation reads and the effective resource limits.
type resourceAllocationSlot struct {
	emptySlot

	store *resourceallocationstore.Store
}

func (s *resourceAllocationSlot) build(d storeDeps) error {
	store, err := resourceallocationstore.New(resourceallocationstore.Deps{
		Pools: d.pools, Gate: d.gate, Audit: audit.New(), Positions: d.positions,
	})
	if err != nil {
		return err
	}
	s.store = store
	return nil
}

func (s *resourceAllocationSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	resourceallocationsrest.Mount(mux, baseURL, s.store, v)
}

func (s *resourceAllocationSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the resource allocation store is not built")
	}
	r.UseResourceAllocations(s.store)
	return nil
}
