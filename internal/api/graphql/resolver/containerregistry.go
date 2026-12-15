package resolver

import (
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/registryapi"
)

// containerRegistryResolvers is the part of the Resolver the ContainerRegistry resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders.
type containerRegistryResolvers struct {
	// ContainerRegistries runs the operations of the container registry server.
	ContainerRegistries registryapi.Ops
}

// UseContainerRegistries sets the operations of the container registry server.
func (r *Resolver) UseContainerRegistries(ops registryapi.Ops) {
	r.ContainerRegistries = ops
}

func (*containerRegistryResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[containerRegistryTypeName] = dataloadgen.NewLoader(r.containerRegistryNodes, opts...)
}
