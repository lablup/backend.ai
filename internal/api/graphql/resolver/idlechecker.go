package resolver

import "github.com/vikstrous/dataloadgen"

// idleCheckerResolvers is the part of the Resolver the IdleChecker resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type idleCheckerResolvers struct{}

func (*idleCheckerResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
