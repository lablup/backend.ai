package resolver

import "github.com/vikstrous/dataloadgen"

// networkResolvers is the part of the Resolver the Network resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type networkResolvers struct{}

func (*networkResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {}
