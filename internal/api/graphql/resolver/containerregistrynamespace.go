package resolver

import "github.com/vikstrous/dataloadgen"

// containerRegistryNamespaceResolvers is the part of the Resolver the ContainerRegistryNamespace resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type containerRegistryNamespaceResolvers struct{}

func (*containerRegistryNamespaceResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
