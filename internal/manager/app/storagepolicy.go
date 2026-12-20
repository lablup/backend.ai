package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	storagepoliciesrest "github.com/lablup/backend.ai/internal/api/rest/storagepolicies"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	storagepolicystore "github.com/lablup/backend.ai/internal/store/api/storagepolicy"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// storagePolicySlot is the slot of the StoragePolicy (REST tag storage-policies).
type storagePolicySlot struct {
	emptySlot
	store *storagepolicystore.Store
}

func (s *storagePolicySlot) build(d storeDeps) error {
	store, err := storagepolicystore.New(storagepolicystore.Deps{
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

func (s *storagePolicySlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	storagepoliciesrest.Mount(mux, baseURL, s.store, v)
}

func (s *storagePolicySlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the storage policy store is not built")
	}
	r.UseStoragePolicies(s.store)
	return nil
}
