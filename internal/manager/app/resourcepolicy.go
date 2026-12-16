package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	resourcepoliciesrest "github.com/lablup/backend.ai/internal/api/rest/resourcepolicies"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	resourcepolicystore "github.com/lablup/backend.ai/internal/store/api/resourcepolicy"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// resourcePolicySlot is the slot of the ResourcePolicy (REST tag resourcepolicies).
type resourcePolicySlot struct {
	emptySlot

	store *resourcepolicystore.Store
}

func (s *resourcePolicySlot) build(d storeDeps) error {
	store, err := resourcepolicystore.New(resourcepolicystore.Deps{
		Pools:     d.pools,
		Gate:      d.gate,
		Audit:     audit.New(),
		Graph:     graph.New(),
		Positions: d.positions,
	})
	if err != nil {
		return err
	}
	s.store = store
	return nil
}

func (s *resourcePolicySlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	resourcepoliciesrest.Mount(mux, baseURL, s.store, v)
}

func (s *resourcePolicySlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the resource policy store is not built")
	}
	r.UseResourcePolicies(s.store)
	return nil
}
