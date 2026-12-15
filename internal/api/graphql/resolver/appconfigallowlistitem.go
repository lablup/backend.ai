package resolver

import "github.com/vikstrous/dataloadgen"

// appConfigAllowListItemResolvers is the part of the Resolver the AppConfigAllowListItem resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type appConfigAllowListItemResolvers struct{}

func (*appConfigAllowListItemResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
