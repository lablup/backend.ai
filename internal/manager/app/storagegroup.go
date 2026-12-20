package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	storagegroupsrest "github.com/lablup/backend.ai/internal/api/rest/storagegroups"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	storagegroupstore "github.com/lablup/backend.ai/internal/store/api/storagegroup"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// storageGroupSlot is the slot of the StorageGroup (REST tag storage-groups).
type storageGroupSlot struct {
	emptySlot
	store *storagegroupstore.Store
}

func (s *storageGroupSlot) build(d storeDeps) error {
	store, err := storagegroupstore.New(storagegroupstore.Deps{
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

func (s *storageGroupSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	storagegroupsrest.Mount(mux, baseURL, s.store, v)
}

func (s *storageGroupSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the storage group store is not built")
	}
	r.UseStorageGroups(s.store)
	return nil
}
