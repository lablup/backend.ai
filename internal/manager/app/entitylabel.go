package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	entitylabelsrest "github.com/lablup/backend.ai/internal/api/rest/entitylabels"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	entitylabelstore "github.com/lablup/backend.ai/internal/store/api/entitylabel"
)

// entityLabelSlot is the slot of the EntityLabel (REST tag entitylabels).
type entityLabelSlot struct {
	emptySlot
	store *entitylabelstore.Store
}

func (s *entityLabelSlot) build(d storeDeps) error {
	store, err := entitylabelstore.New(entitylabelstore.Deps{
		Pools:     d.pools,
		Gate:      d.gate,
		Audit:     audit.New(),
		Positions: d.positions,
	})
	if err != nil {
		return err
	}
	s.store = store
	return nil
}

func (s *entityLabelSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	entitylabelsrest.Mount(mux, baseURL, s.store, v)
}

func (s *entityLabelSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the entity label store is not built")
	}
	r.UseEntityLabels(s.store)
	return nil
}
