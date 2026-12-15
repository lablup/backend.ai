package resolver

import "github.com/vikstrous/dataloadgen"

// bootstrapScriptResolvers is the part of the Resolver the BootstrapScript resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type bootstrapScriptResolvers struct{}

func (*bootstrapScriptResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
