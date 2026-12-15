package resolver

import "github.com/vikstrous/dataloadgen"

// sessionProfileResolvers is the part of the Resolver the SessionProfile resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type sessionProfileResolvers struct{}

func (*sessionProfileResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
