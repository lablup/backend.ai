package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	storagevolumesrest "github.com/lablup/backend.ai/internal/api/rest/storagevolumes"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	storagevolumestore "github.com/lablup/backend.ai/internal/store/api/storagevolume"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// storageVolumeSlot is the slot of the StorageVolume (REST tag storagevolumes): the store, the
// REST tag and the Ops of the resolver.
type storageVolumeSlot struct {
	emptySlot
	store *storagevolumestore.Store
}

func (s *storageVolumeSlot) build(d storeDeps) error {
	st, err := storagevolumestore.New(storagevolumestore.Deps{
		Pools:     d.pools,
		Gate:      d.gate,
		Audit:     audit.New(),
		History:   history.New(),
		Graph:     graph.New(),
		Positions: d.positions,
	})
	if err != nil {
		return err
	}
	s.store = st
	return nil
}

func (s *storageVolumeSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	storagevolumesrest.Mount(mux, baseURL, s.store, v)
}

func (s *storageVolumeSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the storage volume store is not built")
	}
	r.UseStorageVolumes(s.store)
	return nil
}
