package resolver

import "github.com/vikstrous/dataloadgen"

// deploymentResolvers is the part of the Resolver the Deployment resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type deploymentResolvers struct{}

func (*deploymentResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {}
