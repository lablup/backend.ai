package resolver

import "github.com/vikstrous/dataloadgen"

// containerRegistryNamespaceScanResolvers is the part of the Resolver the ContainerRegistryNamespaceScan resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type containerRegistryNamespaceScanResolvers struct{}

func (*containerRegistryNamespaceScanResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
