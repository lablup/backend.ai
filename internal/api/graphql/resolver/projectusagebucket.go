package resolver

import "github.com/vikstrous/dataloadgen"

// projectUsageBucketResolvers is the part of the Resolver the ProjectUsageBucket resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type projectUsageBucketResolvers struct{}

func (*projectUsageBucketResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
