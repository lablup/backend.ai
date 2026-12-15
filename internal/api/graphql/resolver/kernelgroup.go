package resolver

import "github.com/vikstrous/dataloadgen"

// kernelGroupResolvers is the part of the Resolver the KernelGroup resolvers read: its node
// loaders. The KernelGroup has no Ops of its own: its resolvers read the session Ops.
type kernelGroupResolvers struct{}

func (*kernelGroupResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[kernelGroupTypeName] = dataloadgen.NewLoader(r.kernelGroupNodeBatch, opts...)
}
