package resolver

import "github.com/vikstrous/dataloadgen"

// storageNamespaceResolvers is the part of the Resolver the StorageNamespace resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type storageNamespaceResolvers struct{}

func (*storageNamespaceResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
