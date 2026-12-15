package resolver

import "github.com/vikstrous/dataloadgen"

// kernelGroupResolvers is the part of the Resolver the KernelGroup resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type kernelGroupResolvers struct{}

func (*kernelGroupResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
