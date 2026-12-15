package resolver

import "github.com/vikstrous/dataloadgen"

// resourceGroupResolvers is the part of the Resolver the ResourceGroup resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type resourceGroupResolvers struct{}

func (*resourceGroupResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
