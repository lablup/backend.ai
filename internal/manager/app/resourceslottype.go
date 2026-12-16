package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	resourceslottypesrest "github.com/lablup/backend.ai/internal/api/rest/resourceslottypes"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	resourceslottypestore "github.com/lablup/backend.ai/internal/store/api/resourceslottype"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// resourceSlotTypeSlot is the slot of the ResourceSlotType (REST tag resourceslottypes).
type resourceSlotTypeSlot struct {
	emptySlot

	store *resourceslottypestore.Store
}

func (s *resourceSlotTypeSlot) build(d storeDeps) error {
	store, err := resourceslottypestore.New(resourceslottypestore.Deps{
		Pools:     d.pools,
		Gate:      d.gate,
		Audit:     audit.New(),
		Graph:     graph.New(),
		Positions: d.positions,
	})
	if err != nil {
		return err
	}
	s.store = store
	return nil
}

func (s *resourceSlotTypeSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	resourceslottypesrest.Mount(mux, baseURL, s.store, v)
}

func (s *resourceSlotTypeSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the resource slot type store is not built")
	}
	r.UseResourceSlotTypes(s.store)
	return nil
}
