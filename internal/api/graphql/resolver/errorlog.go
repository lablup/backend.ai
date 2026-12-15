package resolver

import "github.com/vikstrous/dataloadgen"

// errorLogResolvers is the part of the Resolver the ErrorLog resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type errorLogResolvers struct{}

func (*errorLogResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {}
