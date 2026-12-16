package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	artifactregistriesrest "github.com/lablup/backend.ai/internal/api/rest/artifactregistries"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/artifactregistry"
	artifactregistrystore "github.com/lablup/backend.ai/internal/store/api/artifactregistry"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// artifactRegistrySlot is the slot of the ArtifactRegistry (REST tag artifactregistries): its store, the REST tag and
// the Ops of the resolver.
type artifactRegistrySlot struct {
	emptySlot
	store *artifactregistrystore.Store
}

func (s *artifactRegistrySlot) build(d storeDeps) error {
	var exts *artifactregistry.Extensions
	for _, r := range d.registries {
		if e, ok := r.(*artifactregistry.Extensions); ok {
			exts = e
		}
	}
	st, err := artifactregistrystore.New(artifactregistrystore.Deps{
		Pools:      d.pools,
		Gate:       d.gate,
		Audit:      audit.New(),
		Graph:      graph.New(),
		History:    history.New(),
		Positions:  d.positions,
		Wakeup:     d.wake,
		Extensions: exts,
	})
	if err != nil {
		return err
	}
	s.store = st
	return nil
}

func (s *artifactRegistrySlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	artifactregistriesrest.Mount(mux, baseURL, s.store, v)
}

func (s *artifactRegistrySlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the artifact registry store is not built")
	}
	r.UseArtifactRegistries(s.store)
	return nil
}
