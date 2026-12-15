package resolver

import "github.com/vikstrous/dataloadgen"

// kernelGroupResolvers is the part of the Resolver the KernelGroup resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It has none: the loader waits for a pipeline read
// form that resolves the owner session before the gate.
type kernelGroupResolvers struct{}

func (*kernelGroupResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
