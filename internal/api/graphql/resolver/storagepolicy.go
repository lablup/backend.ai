package resolver

import "github.com/vikstrous/dataloadgen"

// storagePolicyResolvers is the part of the Resolver the StoragePolicy resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type storagePolicyResolvers struct{}

func (*storagePolicyResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
