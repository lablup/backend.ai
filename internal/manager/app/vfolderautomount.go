package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	vfolderautomountsrest "github.com/lablup/backend.ai/internal/api/rest/vfolderautomounts"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	vfolderautomountstore "github.com/lablup/backend.ai/internal/store/api/vfolderautomount"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// vFolderAutoMountSlot is the slot of the VFolderAutoMount (REST tag vfolder-auto-mounts).
type vFolderAutoMountSlot struct {
	emptySlot
	store *vfolderautomountstore.Store
}

func (s *vFolderAutoMountSlot) build(d storeDeps) error {
	st, err := vfolderautomountstore.New(vfolderautomountstore.Deps{
		Pools:     d.pools,
		Gate:      d.gate,
		Audit:     audit.New(),
		Graph:     graph.New(),
		History:   history.New(),
		Positions: d.positions,
		Wakeup:    d.wake,
	})
	if err != nil {
		return err
	}
	s.store = st
	return nil
}

func (s *vFolderAutoMountSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	vfolderautomountsrest.Mount(mux, baseURL, s.store, v)
}

func (s *vFolderAutoMountSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the vfolder auto mount store is not built")
	}
	r.UseVFolderAutoMounts(s.store)
	return nil
}
