package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	ingressesrest "github.com/lablup/backend.ai/internal/api/rest/ingresses"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/ingress"
	ingressstore "github.com/lablup/backend.ai/internal/store/api/ingress"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// ingressSlot is the slot of the Ingress (REST tag ingresses).
type ingressSlot struct {
	emptySlot
	store *ingressstore.Store
}

func (s *ingressSlot) build(d storeDeps) error {
	reg, err := ingressRegistry(d.registries)
	if err != nil {
		return err
	}
	store, err := ingressstore.New(ingressstore.Deps{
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

func (s *ingressSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	ingressesrest.Mount(mux, baseURL, s.store, v)
}

func (s *ingressSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the ingress store is not built")
	}
	r.UseIngresses(s.store)
	return nil
}

// ingressRegistry returns the registry of the ingress from the list the slots read in
// storeDeps.registries.
func ingressRegistry(list []entityext.Switchable) (*ingress.Registry, error) {
	for _, s := range list {
		if reg, ok := s.(*ingress.Registry); ok {
			return reg, nil
		}
	}
	return nil, errors.New("the ingress registry is not registered")
}
