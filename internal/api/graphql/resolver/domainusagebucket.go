package resolver

import "github.com/vikstrous/dataloadgen"

// domainUsageBucketResolvers is the part of the Resolver the DomainUsageBucket resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type domainUsageBucketResolvers struct{}

func (*domainUsageBucketResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
