package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	storagebackendsrest "github.com/lablup/backend.ai/internal/api/rest/storagebackends"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	storagebackendstore "github.com/lablup/backend.ai/internal/store/api/storagebackend"
)

// storageBackendSlot is the slot of the StorageBackend (REST tag storagebackends): the store of
// the backend and its type, the REST tag and the Ops of the resolver.
type storageBackendSlot struct {
	emptySlot
	store *storagebackendstore.Store
}

func (s *storageBackendSlot) build(d storeDeps) error {
	st, err := storagebackendstore.New(storagebackendstore.Deps{
		Pools:     d.pools,
		Gate:      d.gate,
		Audit:     audit.New(),
		Positions: d.positions,
	})
	if err != nil {
		return err
	}
	s.store = st
	return nil
}

func (s *storageBackendSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	storagebackendsrest.Mount(mux, baseURL, s.store, v)
}

func (s *storageBackendSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the storage backend store is not built")
	}
	r.UseStorageBackends(s.store)
	return nil
}
