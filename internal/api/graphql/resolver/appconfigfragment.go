package resolver

import "github.com/vikstrous/dataloadgen"

// appConfigFragmentResolvers is the part of the Resolver the AppConfigFragment resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type appConfigFragmentResolvers struct{}

func (*appConfigFragmentResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
