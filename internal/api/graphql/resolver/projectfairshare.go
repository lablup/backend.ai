package resolver

import "github.com/vikstrous/dataloadgen"

// projectFairShareResolvers is the part of the Resolver the ProjectFairShare resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type projectFairShareResolvers struct{}

func (*projectFairShareResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
