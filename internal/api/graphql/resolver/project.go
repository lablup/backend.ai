package resolver

import "github.com/vikstrous/dataloadgen"

// projectResolvers is the part of the Resolver the Project resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type projectResolvers struct{}

func (*projectResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {}
