package app

import (
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	metricpresetsrest "github.com/lablup/backend.ai/internal/api/rest/metricpresets"
	"github.com/lablup/backend.ai/internal/api/validate"
	metricpresetservice "github.com/lablup/backend.ai/internal/service/metricpreset"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	metricpresetstore "github.com/lablup/backend.ai/internal/store/api/metricpreset"
	metricpresetcategorystore "github.com/lablup/backend.ai/internal/store/api/metricpresetcategory"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// metricPresetSlot is the slot of the MetricPreset and the MetricPresetCategory (REST tag
// metricpresets).
type metricPresetSlot struct {
	emptySlot
	presets    *metricpresetstore.Store
	categories *metricpresetcategorystore.Store
	runner     *metricpresetservice.Service
}

func (s *metricPresetSlot) build(d storeDeps) error {
	presets, err := metricpresetstore.New(metricpresetstore.Deps{
		Pools:     d.pools,
		Gate:      d.gate,
		Audit:     audit.New(),
		Graph:     graph.New(),
		Positions: d.positions,
	})
	if err != nil {
		return err
	}
	categories, err := metricpresetcategorystore.New(metricpresetcategorystore.Deps{
		Pools:     d.pools,
		Gate:      d.gate,
		Audit:     audit.New(),
		Graph:     graph.New(),
		Positions: d.positions,
	})
	if err != nil {
		return err
	}
	var metrics metricpresetservice.MetricStore = metricpresetservice.Unconfigured{}
	if d.metricStoreURL != "" {
		metrics, err = metricpresetservice.NewPrometheus(metricpresetservice.PrometheusOptions{BaseURL: d.metricStoreURL})
		if err != nil {
			return err
		}
	}
	runner, err := metricpresetservice.New(metricpresetservice.Deps{Store: presets, Metrics: metrics}, metricpresetservice.Options{})
	if err != nil {
		return err
	}
	s.presets, s.categories, s.runner = presets, categories, runner
	return nil
}

func (s *metricPresetSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	metricpresetsrest.Mount(mux, baseURL, metricpresetsrest.Ops{Presets: s.presets, Categories: s.categories, Runner: s.runner}, v)
}

func (s *metricPresetSlot) connect(r *resolver.Resolver) error {
	r.UseMetricPresets(s.presets)
	r.UseMetricPresetCategories(s.categories)
	r.UseMetricPresetRunner(s.runner)
	return nil
}
