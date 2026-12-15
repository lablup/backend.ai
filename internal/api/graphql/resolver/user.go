package resolver

import "github.com/vikstrous/dataloadgen"

// userResolvers is the part of the Resolver the User resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type userResolvers struct{}

func (*userResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {}
