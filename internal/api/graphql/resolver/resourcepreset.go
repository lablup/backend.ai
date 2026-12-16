package resolver

import (
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/resourcepresetapi"
)

// resourcePresetResolvers is the part of the Resolver the ResourcePreset resolvers read: its Ops
// field and, in addNodeLoaders, its node loader.
type resourcePresetResolvers struct {
	// ResourcePresets runs the operations of the ResourcePreset.
	ResourcePresets resourcepresetapi.Ops
}

func (*resourcePresetResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[resourcePresetTypeName] = dataloadgen.NewLoader(r.resourcePresetNodes, opts...)
}

// UseResourcePresets gives the resolver the Ops of the ResourcePresets.
func (r *Resolver) UseResourcePresets(ops resourcepresetapi.Ops) { r.ResourcePresets = ops }
