package resolver

import "github.com/vikstrous/dataloadgen"

// resourceAllocationResolvers is the part of the Resolver the ResourceAllocation resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type resourceAllocationResolvers struct{}

func (*resourceAllocationResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
