package resolver

import "github.com/vikstrous/dataloadgen"

// entityLabelResolvers is the part of the Resolver the EntityLabel resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type entityLabelResolvers struct{}

func (*entityLabelResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
