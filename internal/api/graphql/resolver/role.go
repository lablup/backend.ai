package resolver

import "github.com/vikstrous/dataloadgen"

// roleResolvers is the part of the Resolver the Role resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type roleResolvers struct{}

func (*roleResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {}
