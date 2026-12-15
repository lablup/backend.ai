package resolver

import "github.com/vikstrous/dataloadgen"

// appConfigDefinitionResolvers is the part of the Resolver the AppConfigDefinition resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type appConfigDefinitionResolvers struct{}

func (*appConfigDefinitionResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
