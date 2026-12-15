package resolver

import "github.com/vikstrous/dataloadgen"

// storageBackendResolvers is the part of the Resolver the StorageBackend resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type storageBackendResolvers struct{}

func (*storageBackendResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
