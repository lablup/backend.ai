package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	retentionpoliciesrest "github.com/lablup/backend.ai/internal/api/rest/retentionpolicies"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	retentionpolicystore "github.com/lablup/backend.ai/internal/store/api/retentionpolicy"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// retentionPolicySlot is the slot of the RetentionPolicy (REST tag retentionpolicies).
type retentionPolicySlot struct {
	emptySlot
	store *retentionpolicystore.Store
}

func (s *retentionPolicySlot) build(d storeDeps) error {
	store, err := retentionpolicystore.New(retentionpolicystore.Deps{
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

func (s *retentionPolicySlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	retentionpoliciesrest.Mount(mux, baseURL, s.store, v)
}

func (s *retentionPolicySlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the retention policy store is not built")
	}
	r.UseRetentionPolicies(s.store)
	return nil
}
