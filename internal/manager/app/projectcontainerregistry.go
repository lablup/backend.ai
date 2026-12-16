package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	projectsrest "github.com/lablup/backend.ai/internal/api/rest/projectcontainerregistries"
	"github.com/lablup/backend.ai/internal/api/validate"
	namespacestore "github.com/lablup/backend.ai/internal/store/api/containerregistrynamespace"
)

// projectContainerRegistrySlot is the slot of the ProjectContainerRegistry (REST tag
// projectcontainerregistries). The relation is stored by the namespace store.
type projectContainerRegistrySlot struct {
	emptySlot
	store *namespacestore.ProjectStore
}

func (s *projectContainerRegistrySlot) build(d storeDeps) error {
	namespaces, err := slotOf[*containerRegistryNamespaceSlot](d)
	if err != nil {
		return err
	}
	s.store = namespaces.store.Projects()
	return nil
}

func (s *projectContainerRegistrySlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	projectsrest.Mount(mux, baseURL, s.store, v)
}

func (s *projectContainerRegistrySlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the project container registry store is not built")
	}
	r.UseProjectContainerRegistries(s.store)
	return nil
}
