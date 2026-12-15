package resolver

import "github.com/vikstrous/dataloadgen"

// clientIPMaskingPolicyResolvers is the part of the Resolver the ClientIPMaskingPolicy resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type clientIPMaskingPolicyResolvers struct{}

func (*clientIPMaskingPolicyResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
