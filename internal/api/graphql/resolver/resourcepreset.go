package resolver

import "github.com/vikstrous/dataloadgen"

// resourcePresetResolvers is the part of the Resolver the ResourcePreset resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type resourcePresetResolvers struct{}

func (*resourcePresetResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
