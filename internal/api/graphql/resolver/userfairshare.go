package resolver

import "github.com/vikstrous/dataloadgen"

// userFairShareResolvers is the part of the Resolver the UserFairShare resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type userFairShareResolvers struct{}

func (*userFairShareResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
