package resolver

import "github.com/vikstrous/dataloadgen"

// entityShareResolvers is the part of the Resolver the EntityShare resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type entityShareResolvers struct{}

func (*entityShareResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
