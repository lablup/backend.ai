package resolver

import "github.com/vikstrous/dataloadgen"

// sessionGroupResolvers is the part of the Resolver the SessionGroup resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type sessionGroupResolvers struct{}

func (*sessionGroupResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
