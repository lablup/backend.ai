package resolver

import (
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/metricpresetapi"
	"github.com/lablup/backend.ai/internal/api/metricpresetcategoryapi"
)

// metricPresetResolvers is the part of the Resolver the MetricPreset and MetricPresetCategory
// resolvers read: their Ops fields and, in addNodeLoaders, their node loaders.
type metricPresetResolvers struct {
	// MetricPresets runs the operations of the MetricPreset.
	MetricPresets metricpresetapi.Ops
	// MetricPresetCategories runs the operations of the MetricPresetCategory.
	MetricPresetCategories metricpresetcategoryapi.Ops
	// MetricPresetRunner runs the metric presets.
	MetricPresetRunner metricpresetapi.Runner
}

func (*metricPresetResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[metricPresetTypeName] = dataloadgen.NewLoader(r.metricPresetNodes, opts...)
	nodes[metricPresetCategoryTypeName] = dataloadgen.NewLoader(r.metricPresetCategoryNodes, opts...)
}

// UseMetricPresets gives the resolver the Ops of the MetricPresets.
func (r *Resolver) UseMetricPresets(ops metricpresetapi.Ops) { r.MetricPresets = ops }

// UseMetricPresetCategories gives the resolver the Ops of the MetricPresetCategories.
func (r *Resolver) UseMetricPresetCategories(ops metricpresetcategoryapi.Ops) {
	r.MetricPresetCategories = ops
}

// UseMetricPresetRunner gives the resolver the Runner of the metric presets.
func (r *Resolver) UseMetricPresetRunner(run metricpresetapi.Runner) { r.MetricPresetRunner = run }
