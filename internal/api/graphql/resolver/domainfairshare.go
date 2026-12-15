package resolver

import "github.com/vikstrous/dataloadgen"

// domainFairShareResolvers is the part of the Resolver the DomainFairShare resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type domainFairShareResolvers struct{}

func (*domainFairShareResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
