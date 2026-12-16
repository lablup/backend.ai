package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	namespacesrest "github.com/lablup/backend.ai/internal/api/rest/containerregistrynamespaces"
	"github.com/lablup/backend.ai/internal/api/validate"
	namespaceservice "github.com/lablup/backend.ai/internal/service/containerregistrynamespace"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	namespacestore "github.com/lablup/backend.ai/internal/store/api/containerregistrynamespace"
	scanstore "github.com/lablup/backend.ai/internal/store/api/containerregistrynamespacescan"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// containerRegistryNamespaceSlot is the slot of the ContainerRegistryNamespace (REST tag containerregistrynamespaces).
type containerRegistryNamespaceSlot struct {
	store *namespacestore.Store
	quota *namespaceservice.Service
	scans *scanstore.Store
}

func (s *containerRegistryNamespaceSlot) build(d storeDeps) error {
	scans, err := slotOf[*containerRegistryNamespaceScanSlot](d)
	if err != nil {
		return err
	}
	store, err := namespacestore.New(namespacestore.Deps{
		Pools:     d.pools,
		Gate:      d.gate,
		Audit:     audit.New(),
		Graph:     graph.New(),
		History:   history.New(),
		Positions: d.positions,
		Wakeup:    d.wake,
		Secrets:   d.secrets,
	})
	if err != nil {
		return err
	}
	quota, err := namespaceservice.New(namespaceservice.Deps{Store: store, Registry: d.registry})
	if err != nil {
		return err
	}
	s.store = store
	s.quota = quota
	s.scans = scans.store
	return nil
}

func (s *containerRegistryNamespaceSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	namespacesrest.Mount(mux, baseURL, namespacesrest.Ops{Namespaces: s.store, Quota: s.quota, Scans: s.scans}, v)
}

// openPaths is the webhook of Harbor: the Authorization header is its secret, so it takes no
// user.
func (*containerRegistryNamespaceSlot) openPaths() []string {
	return []string{"POST " + apiPrefix + "/v2/container-registry-namespaces/webhooks/harbor"}
}

func (s *containerRegistryNamespaceSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the container registry namespace store is not built")
	}
	r.UseContainerRegistryNamespaces(s.store)
	r.UseContainerRegistryNamespaceQuota(s.quota)
	return nil
}
