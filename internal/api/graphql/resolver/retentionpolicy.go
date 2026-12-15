package resolver

import "github.com/vikstrous/dataloadgen"

// retentionPolicyResolvers is the part of the Resolver the RetentionPolicy resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type retentionPolicyResolvers struct{}

func (*retentionPolicyResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
