package resolver

import "github.com/vikstrous/dataloadgen"

// containerRegistryResolvers is the part of the Resolver the ContainerRegistry resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type containerRegistryResolvers struct{}

func (*containerRegistryResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
