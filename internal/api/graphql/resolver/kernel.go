package resolver

import "github.com/vikstrous/dataloadgen"

// kernelResolvers is the part of the Resolver the Kernel resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type kernelResolvers struct{}

func (*kernelResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {}
