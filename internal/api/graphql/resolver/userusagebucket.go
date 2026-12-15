package resolver

import "github.com/vikstrous/dataloadgen"

// userUsageBucketResolvers is the part of the Resolver the UserUsageBucket resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type userUsageBucketResolvers struct{}

func (*userUsageBucketResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
