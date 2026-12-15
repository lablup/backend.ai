package resolver

import "github.com/vikstrous/dataloadgen"

// projectContainerRegistryResolvers is the part of the Resolver the ProjectContainerRegistry resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type projectContainerRegistryResolvers struct{}

func (*projectContainerRegistryResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
