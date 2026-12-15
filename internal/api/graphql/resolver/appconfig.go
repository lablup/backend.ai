package resolver

import "github.com/vikstrous/dataloadgen"

// appConfigResolvers is the part of the Resolver the AppConfig resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type appConfigResolvers struct{}

func (*appConfigResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {}
