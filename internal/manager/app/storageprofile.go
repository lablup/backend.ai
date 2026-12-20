package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	storageprofilesrest "github.com/lablup/backend.ai/internal/api/rest/storageprofiles"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	storageprofilestore "github.com/lablup/backend.ai/internal/store/api/storageprofile"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// storageProfileSlot is the slot of the StorageProfile (REST tag storage-profiles).
type storageProfileSlot struct {
	emptySlot
	store *storageprofilestore.Store
}

func (s *storageProfileSlot) build(d storeDeps) error {
	store, err := storageprofilestore.New(storageprofilestore.Deps{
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

func (s *storageProfileSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	storageprofilesrest.Mount(mux, baseURL, s.store, v)
}

func (s *storageProfileSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the storage profile store is not built")
	}
	r.UseStorageProfiles(s.store)
	return nil
}
