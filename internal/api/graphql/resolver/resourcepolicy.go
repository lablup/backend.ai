package resolver

import "github.com/vikstrous/dataloadgen"

// resourcePolicyResolvers is the part of the Resolver the ResourcePolicy resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type resourcePolicyResolvers struct{}

func (*resourcePolicyResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
