package resolver

import "github.com/vikstrous/dataloadgen"

// modelCardResolvers is the part of the Resolver the ModelCard resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type modelCardResolvers struct{}

func (*modelCardResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {}
