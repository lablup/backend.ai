package resolver

import (
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/resourcegroupapi"
)

// resourceGroupResolvers is the part of the Resolver the ResourceGroup resolvers read: its Ops
// field and, in addNodeLoaders, its node loader.
type resourceGroupResolvers struct {
	// ResourceGroups runs the operations of the resource group.
	ResourceGroups resourcegroupapi.Ops
}

// UseResourceGroups sets the operations of the resource group.
func (r *Resolver) UseResourceGroups(ops resourcegroupapi.Ops) { r.ResourceGroups = ops }

func (*resourceGroupResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[resourceGroupTypeName] = dataloadgen.NewLoader(r.resourceGroupNodes, opts...)
}
