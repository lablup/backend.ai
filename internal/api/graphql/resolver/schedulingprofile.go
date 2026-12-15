package resolver

import "github.com/vikstrous/dataloadgen"

// schedulingProfileResolvers is the part of the Resolver the SchedulingProfile resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type schedulingProfileResolvers struct{}

func (*schedulingProfileResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
