package app

import (
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	runtimevariantsrest "github.com/lablup/backend.ai/internal/api/rest/runtimevariants"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	runtimevariantstore "github.com/lablup/backend.ai/internal/store/api/runtimevariant"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// runtimeVariantSlot is the slot of the RuntimeVariant and the RuntimeVariantPreset (REST tag
// runtimevariants).
type runtimeVariantSlot struct {
	emptySlot
	variants *runtimevariantstore.VariantStore
	presets  *runtimevariantstore.PresetStore
}

func (s *runtimeVariantSlot) build(d storeDeps) error {
	deps := runtimevariantstore.Deps{
		Pools:     d.pools,
		Gate:      d.gate,
		Audit:     audit.New(),
		Graph:     graph.New(),
		Positions: d.positions,
	}
	variants, err := runtimevariantstore.New(deps)
	if err != nil {
		return err
	}
	presets, err := runtimevariantstore.NewPreset(deps)
	if err != nil {
		return err
	}
	s.variants, s.presets = variants, presets
	return nil
}

func (s *runtimeVariantSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	runtimevariantsrest.Mount(mux, baseURL, runtimevariantsrest.Ops{Variants: s.variants, Presets: s.presets}, v)
}

func (s *runtimeVariantSlot) connect(r *resolver.Resolver) error {
	if s.variants == nil || s.presets == nil {
		return errors.New("the runtime variant store is not built")
	}
	r.UseRuntimeVariants(s.variants)
	r.UseRuntimeVariantPresets(s.presets)
	return nil
}
