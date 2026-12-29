package app

import (
	"errors"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	ingressfrontendstore "github.com/lablup/backend.ai/internal/store/api/ingressfrontend"
)

// ingressFrontendSlot is the slot of the IngressFrontend. It has no REST tag yet.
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
	})
	if err != nil {
		return err
	}
	s.store = store
	return nil
}

func (s *ingressFrontendSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the ingress frontend store is not built")
	}
	r.UseIngressFrontends(s.store)
	return nil
}
