package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	artifactsrest "github.com/lablup/backend.ai/internal/api/rest/artifacts"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/artifactregistry"
	artifactstore "github.com/lablup/backend.ai/internal/store/api/artifact"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// artifactSlot is the slot of the Artifact (REST tag artifacts): its store, the REST tag and
// the Ops of the resolver.
type artifactSlot struct {
	emptySlot
	store *artifactstore.Store
}

func (s *artifactSlot) build(d storeDeps) error {
	var exts *artifactregistry.Extensions
	for _, r := range d.registries {
		if e, ok := r.(*artifactregistry.Extensions); ok {
			exts = e
		}
	}
	st, err := artifactstore.New(artifactstore.Deps{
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

func (s *artifactSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	artifactsrest.Mount(mux, baseURL, s.store, v)
}

func (s *artifactSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the artifact store is not built")
	}
	r.UseArtifacts(s.store)
	return nil
}
