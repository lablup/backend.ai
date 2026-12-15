package resolver

import "github.com/vikstrous/dataloadgen"

// kernelGroupResolvers is the part of the Resolver the KernelGroup resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders.
type kernelGroupResolvers struct{}

func (*kernelGroupResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[kernelGroupTypeName] = dataloadgen.NewLoader(r.kernelGroupNodeBatch, opts...)
}
