package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	artifactrevisionsrest "github.com/lablup/backend.ai/internal/api/rest/artifactrevisions"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/artifactregistry"
	artifactrevisionstore "github.com/lablup/backend.ai/internal/store/api/artifactrevision"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// artifactRevisionSlot is the slot of the ArtifactRevision (REST tag artifactrevisions): its store, the REST tag and
// the Ops of the resolver.
type artifactRevisionSlot struct {
	emptySlot
	store *artifactrevisionstore.Store
}

func (s *artifactRevisionSlot) build(d storeDeps) error {
	var exts *artifactregistry.Extensions
	for _, r := range d.registries {
		if e, ok := r.(*artifactregistry.Extensions); ok {
			exts = e
		}
	}
	st, err := artifactrevisionstore.New(artifactrevisionstore.Deps{
		Pools:      d.pools,
		Gate:       d.gate,
		Audit:      audit.New(),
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

func (s *artifactRevisionSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	artifactrevisionsrest.Mount(mux, baseURL, s.store, v)
}

func (s *artifactRevisionSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the artifact revision store is not built")
	}
	r.UseArtifactRevisions(s.store)
	return nil
}
