package resolver

import "github.com/vikstrous/dataloadgen"

// loginClientTypeResolvers is the part of the Resolver the LoginClientType resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type loginClientTypeResolvers struct{}

func (*loginClientTypeResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
