package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	namespacesrest "github.com/lablup/backend.ai/internal/api/rest/containerregistrynamespaces"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	namespacestore "github.com/lablup/backend.ai/internal/store/api/containerregistrynamespace"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// containerRegistryNamespaceSlot is the slot of the ContainerRegistryNamespace (REST tag containerregistrynamespaces).
type containerRegistryNamespaceSlot struct {
	emptySlot
	store *namespacestore.Store
}

func (s *containerRegistryNamespaceSlot) build(d storeDeps) error {
	store, err := namespacestore.New(namespacestore.Deps{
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
	s.store = store
	return nil
}

func (s *containerRegistryNamespaceSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	namespacesrest.Mount(mux, baseURL, s.store, v)
}

func (s *containerRegistryNamespaceSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the container registry namespace store is not built")
	}
	r.UseContainerRegistryNamespaces(s.store)
	return nil
}
