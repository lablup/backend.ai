package resolver

import "github.com/vikstrous/dataloadgen"

// storageProfileResolvers is the part of the Resolver the StorageProfile resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type storageProfileResolvers struct{}

func (*storageProfileResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
