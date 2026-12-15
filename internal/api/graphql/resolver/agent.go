package resolver

import "github.com/vikstrous/dataloadgen"

// agentResolvers is the part of the Resolver the Agent resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type agentResolvers struct{}

func (*agentResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {}
