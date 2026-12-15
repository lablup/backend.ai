package resolver

import "github.com/vikstrous/dataloadgen"

// metricPresetResolvers is the part of the Resolver the MetricPreset resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type metricPresetResolvers struct{}

func (*metricPresetResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
