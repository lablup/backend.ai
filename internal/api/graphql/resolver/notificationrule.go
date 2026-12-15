package resolver

import "github.com/vikstrous/dataloadgen"

// notificationRuleResolvers is the part of the Resolver the NotificationRule resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type notificationRuleResolvers struct{}

func (*notificationRuleResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
