package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	ingressfrontendsrest "github.com/lablup/backend.ai/internal/api/rest/ingressfrontends"
	"github.com/lablup/backend.ai/internal/api/validate"
	ingressfrontendstore "github.com/lablup/backend.ai/internal/store/api/ingressfrontend"
)

// ingressFrontendSlot is the slot of the IngressFrontend (REST tag ingressfrontends).
type ingressFrontendSlot struct {
	emptySlot
	store *ingressfrontendstore.Store
}

func (s *ingressFrontendSlot) build(d storeDeps) error {
	store, err := ingressfrontendstore.New(ingressfrontendstore.Deps{
		Pools:     d.pools,
		Gate:      d.gate,
		Audit:     d.audit,
		Positions: d.positions,
		Wakeup:    d.wake,
	})
	if err != nil {
		return err
	}
	s.store = store
	return nil
}

func (s *ingressFrontendSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	ingressfrontendsrest.Mount(mux, baseURL, s.store, v)
}

func (s *ingressFrontendSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the ingress frontend store is not built")
	}
	r.UseIngressFrontends(s.store)
	return nil
}
