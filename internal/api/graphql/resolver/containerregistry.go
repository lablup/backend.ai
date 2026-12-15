package resolver

import (
	"errors"

	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/registryapi"
)

// containerRegistryResolvers is the part of the Resolver the ContainerRegistry resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders.
type containerRegistryResolvers struct {
	// Registries runs the operations of the container registry server. Set it with
	// WithRegistries.
	Registries registryapi.Ops
}

// WithRegistries sets the operations of the container registry server. The ops are required.
func (r *Resolver) WithRegistries(registries registryapi.Ops) error {
	if registries == nil {
		return errors.New("resolver: the container registry Ops is required")
	}
	r.Registries = registries
	return nil
}

func (*containerRegistryResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[containerRegistryTypeName] = dataloadgen.NewLoader(r.containerRegistryNodes, opts...)
}
