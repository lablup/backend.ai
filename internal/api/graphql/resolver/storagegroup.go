package resolver

import "github.com/vikstrous/dataloadgen"

// storageGroupResolvers is the part of the Resolver the StorageGroup resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type storageGroupResolvers struct{}

func (*storageGroupResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
