package resolver

import "github.com/vikstrous/dataloadgen"

// loginSessionResolvers is the part of the Resolver the LoginSession resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type loginSessionResolvers struct{}

func (*loginSessionResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
