package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	scansrest "github.com/lablup/backend.ai/internal/api/rest/containerregistrynamespacescans"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	scanstore "github.com/lablup/backend.ai/internal/store/api/containerregistrynamespacescan"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// containerRegistryNamespaceScanSlot is the slot of the ContainerRegistryNamespaceScan (REST tag
// containerregistrynamespacescans). The namespace slot reads its store for the scan, the webhook
// and the scans of a namespace.
type containerRegistryNamespaceScanSlot struct {
	emptySlot
	store *scanstore.Store
}

func (s *containerRegistryNamespaceScanSlot) build(d storeDeps) error {
	store, err := scanstore.New(scanstore.Deps{
		Pools:     d.pools,
		Gate:      d.gate,
		Audit:     audit.New(),
		History:   history.New(),
		Positions: d.positions,
		Wakeup:    d.wake,
	})
	if err != nil {
		return err
	}
	s.store = store
	return nil
}

func (s *containerRegistryNamespaceScanSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	scansrest.Mount(mux, baseURL, s.store, v)
}

func (s *containerRegistryNamespaceScanSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the container registry namespace scan store is not built")
	}
	r.UseContainerRegistryNamespaceScans(s.store)
	return nil
}
