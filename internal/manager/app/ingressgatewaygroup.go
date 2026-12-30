package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	ingressgatewaygroupsrest "github.com/lablup/backend.ai/internal/api/rest/ingressgatewaygroups"
	"github.com/lablup/backend.ai/internal/api/validate"
	ingressgatewaygroupstore "github.com/lablup/backend.ai/internal/store/api/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// ingressGatewayGroupSlot is the slot of the ingress gateway group (REST tag ingress-gateway-groups).
type ingressGatewayGroupSlot struct {
	emptySlot
	store *ingressgatewaygroupstore.Store
}

func (s *ingressGatewayGroupSlot) build(d storeDeps) error {
	store, err := ingressgatewaygroupstore.New(ingressgatewaygroupstore.Deps{
		Pools:     d.pools,
		Gate:      d.gate,
		Audit:     d.audit,
		Graph:     graph.New(),
		Positions: d.positions,
	})
	if err != nil {
		return err
	}
	s.store = store
	return nil
}

func (s *ingressGatewayGroupSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	ingressgatewaygroupsrest.Mount(mux, baseURL, s.store, v)
}

func (s *ingressGatewayGroupSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the ingress gateway group store is not built")
	}
	r.UseIngressGatewayGroups(s.store)
	return nil
}
