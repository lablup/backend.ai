package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	ingressgatewaysrest "github.com/lablup/backend.ai/internal/api/rest/ingressgateways"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/ingressgateway"
	ingressgatewaystore "github.com/lablup/backend.ai/internal/store/api/ingressgateway"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// ingressGatewaySlot is the slot of the Ingress gateway (REST tag ingress gateways).
type ingressGatewaySlot struct {
	emptySlot
	store *ingressgatewaystore.Store
}

func (s *ingressGatewaySlot) build(d storeDeps) error {
	reg, err := ingressGatewayRegistry(d.registries)
	if err != nil {
		return err
	}
	store, err := ingressgatewaystore.New(ingressgatewaystore.Deps{
		Pools:     d.pools,
		Gate:      d.gate,
		Audit:     d.audit,
		Graph:     graph.New(),
		Positions: d.positions,
		Registry:  reg,
	})
	if err != nil {
		return err
	}
	s.store = store
	return nil
}

func (s *ingressGatewaySlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	ingressgatewaysrest.Mount(mux, baseURL, s.store, v)
}

func (s *ingressGatewaySlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the ingress gateway store is not built")
	}
	r.UseIngressGateways(s.store)
	return nil
}

// ingressGatewayRegistry returns the registry of the ingress gateway from the list the slots read in
// storeDeps.registries.
func ingressGatewayRegistry(list []entityext.Switchable) (*ingressgateway.Registry, error) {
	for _, s := range list {
		if reg, ok := s.(*ingressgateway.Registry); ok {
			return reg, nil
		}
	}
	return nil, errors.New("the ingress gateway registry is not registered")
}
