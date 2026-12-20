package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	clientipmaskingpoliciesrest "github.com/lablup/backend.ai/internal/api/rest/clientipmaskingpolicies"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	clientipmaskingstore "github.com/lablup/backend.ai/internal/store/api/clientipmasking"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// clientIPMaskingPolicySlot is the slot of the ClientIPMaskingPolicy (REST tag clientipmaskingpolicies).
type clientIPMaskingPolicySlot struct {
	emptySlot
	store *clientipmaskingstore.Store
}

func (s *clientIPMaskingPolicySlot) build(d storeDeps) error {
	store, err := clientipmaskingstore.New(clientipmaskingstore.Deps{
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

func (s *clientIPMaskingPolicySlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	clientipmaskingpoliciesrest.Mount(mux, baseURL, s.store, v)
}

func (s *clientIPMaskingPolicySlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the client IP masking policy store is not built")
	}
	r.UseClientIPMaskingPolicies(s.store)
	return nil
}
