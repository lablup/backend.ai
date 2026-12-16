package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	artifactstoragesrest "github.com/lablup/backend.ai/internal/api/rest/artifactstorages"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/artifactstorage"
	artifactstoragestore "github.com/lablup/backend.ai/internal/store/api/artifactstorage"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// artifactStorageSlot is the slot of the ArtifactStorage (REST tag artifactstorages): the
// store, the REST tag and the Ops of the resolver. It holds the entity extension registry of
// the storage types, which the storage namespace slot reads.
type artifactStorageSlot struct {
	emptySlot
	registry *artifactstorage.Registry
	store    *artifactstoragestore.Store
}

func (s *artifactStorageSlot) build(d storeDeps) error {
	reg, err := artifactstorage.NewRegistry()
	if err != nil {
		return err
	}
	st, err := artifactstoragestore.New(artifactstoragestore.Deps{
		Pools:     d.pools,
		Gate:      d.gate,
		Audit:     audit.New(),
		Graph:     graph.New(),
		Positions: d.positions,
		Registry:  reg,
	})
	if err != nil {
		return err
	}
	s.registry, s.store = reg, st
	return nil
}

func (s *artifactStorageSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	artifactstoragesrest.Mount(mux, baseURL, s.store, v)
}

func (s *artifactStorageSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the artifact storage store is not built")
	}
	r.UseArtifactStorages(s.store)
	return nil
}
