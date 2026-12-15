package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	registriesrest "github.com/lablup/backend.ai/internal/api/rest/containerregistries"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	registrystore "github.com/lablup/backend.ai/internal/store/api/containerregistry"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// containerRegistrySlot is the slot of the ContainerRegistry (REST tag containerregistries).
type containerRegistrySlot struct {
	emptySlot
	store *registrystore.Store
}

func (s *containerRegistrySlot) build(d storeDeps) error {
	store, err := registrystore.New(registrystore.Deps{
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

func (s *containerRegistrySlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	registriesrest.Mount(mux, baseURL, s.store, v)
}

func (s *containerRegistrySlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the container registry store is not built")
	}
	r.UseContainerRegistries(s.store)
	return nil
}
