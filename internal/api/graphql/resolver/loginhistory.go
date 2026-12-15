package resolver

import "github.com/vikstrous/dataloadgen"

// loginHistoryResolvers is the part of the Resolver the LoginHistory resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type loginHistoryResolvers struct{}

func (*loginHistoryResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
