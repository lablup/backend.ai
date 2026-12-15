package resolver

import "github.com/vikstrous/dataloadgen"

// notificationChannelResolvers is the part of the Resolver the NotificationChannel resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type notificationChannelResolvers struct{}

func (*notificationChannelResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
