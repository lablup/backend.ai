package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	ingressgroupsrest "github.com/lablup/backend.ai/internal/api/rest/ingressgroups"
	"github.com/lablup/backend.ai/internal/api/validate"
	ingressgroupstore "github.com/lablup/backend.ai/internal/store/api/ingressgroup"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// ingressGroupSlot is the slot of the IngressGroup (REST tag ingressgroups).
type ingressGroupSlot struct {
	emptySlot
	store *ingressgroupstore.Store
}

func (s *ingressGroupSlot) build(d storeDeps) error {
	store, err := ingressgroupstore.New(ingressgroupstore.Deps{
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

func (s *ingressGroupSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	ingressgroupsrest.Mount(mux, baseURL, s.store, v)
}

func (s *ingressGroupSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the ingress group store is not built")
	}
	r.UseIngressGroups(s.store)
	return nil
}
