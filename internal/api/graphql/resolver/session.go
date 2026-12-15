package resolver

import "github.com/vikstrous/dataloadgen"

// sessionResolvers is the part of the Resolver the Session resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type sessionResolvers struct{}

func (*sessionResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {}
