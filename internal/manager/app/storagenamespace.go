package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	storagenamespacesrest "github.com/lablup/backend.ai/internal/api/rest/storagenamespaces"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	storagenamespacestore "github.com/lablup/backend.ai/internal/store/api/storagenamespace"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// storageNamespaceSlot is the slot of the StorageNamespace (REST tag storagenamespaces): the
// store, the REST tag and the Ops of the resolver. The store reads the registry of the storage
// types from the artifact storage slot.
type storageNamespaceSlot struct {
	emptySlot
	store *storagenamespacestore.Store
}

func (s *storageNamespaceSlot) build(d storeDeps) error {
	storages, err := slotOf[*artifactStorageSlot](d)
	if err != nil {
		return err
	}
	st, err := storagenamespacestore.New(storagenamespacestore.Deps{
		Pools:     d.pools,
		Gate:      d.gate,
		Audit:     audit.New(),
		Graph:     graph.New(),
		Positions: d.positions,
		Registry:  storages.registry,
	})
	if err != nil {
		return err
	}
	s.store = st
	return nil
}

func (s *storageNamespaceSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	storagenamespacesrest.Mount(mux, baseURL, s.store, v)
}

func (s *storageNamespaceSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the storage namespace store is not built")
	}
	r.UseStorageNamespaces(s.store)
	return nil
}
