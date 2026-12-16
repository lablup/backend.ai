package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	vfoldersrest "github.com/lablup/backend.ai/internal/api/rest/vfolders"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	vfolderstore "github.com/lablup/backend.ai/internal/store/api/vfolder"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// vFolderSlot is the slot of the VFolder (REST tag vfolders).
type vFolderSlot struct {
	emptySlot
	store *vfolderstore.Store
}

func (s *vFolderSlot) build(d storeDeps) error {
	st, err := vfolderstore.New(vfolderstore.Deps{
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

func (s *vFolderSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	vfoldersrest.Mount(mux, baseURL, s.store, v)
}

func (s *vFolderSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the vfolder store is not built")
	}
	r.UseVFolders(s.store)
	return nil
}
