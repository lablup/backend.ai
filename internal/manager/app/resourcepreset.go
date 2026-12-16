package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/api/resourcepresetapi"
	resourcepresetsrest "github.com/lablup/backend.ai/internal/api/rest/resourcepresets"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	resourcepresetstore "github.com/lablup/backend.ai/internal/store/api/resourcepreset"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// resourcePresetSlot is the slot of the ResourcePreset (REST tag resource-presets).
type resourcePresetSlot struct {
	emptySlot

	store *resourcepresetstore.Store
}

func (s *resourcePresetSlot) build(d storeDeps) error {
	store, err := resourcepresetstore.New(resourcepresetstore.Deps{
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

func (s *resourcePresetSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	resourcepresetsrest.Mount(mux, baseURL, resourcepresetapi.Stores{ResourcePresets: s.store}, v)
}

func (s *resourcePresetSlot) connect(r *resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the resource preset store is not built")
	}
	r.UseResourcePresets(s.store)
	return nil
}
