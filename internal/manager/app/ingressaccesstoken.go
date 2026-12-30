package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	ingressaccesstokensrest "github.com/lablup/backend.ai/internal/api/rest/ingressaccesstokens"
	"github.com/lablup/backend.ai/internal/api/validate"
	ingressaccesstokenstore "github.com/lablup/backend.ai/internal/store/api/ingressaccesstoken"
)

// ingressAccessTokenSlot is the slot of the access tokens of the ingress frontends (REST tag
// ingressaccesstokens).
type ingressAccessTokenSlot struct {
	emptySlot
	store *ingressaccesstokenstore.Store
}

func (s *ingressAccessTokenSlot) build(d storeDeps) error {
	store, err := ingressaccesstokenstore.New(ingressaccesstokenstore.Deps{
		Pools:     d.pools,
		Gate:      d.gate,
		Audit:     d.audit,
		Positions: d.positions,
	}, ingressaccesstokenstore.Options{})
	if err != nil {
		return err
	}
	s.store = store
	return nil
}

func (s *ingressAccessTokenSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	ingressaccesstokensrest.Mount(mux, baseURL, s.store, v)
}

func (s *ingressAccessTokenSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the ingress access token store is not built")
	}
	r.UseIngressAccessTokens(s.store)
	return nil
}
