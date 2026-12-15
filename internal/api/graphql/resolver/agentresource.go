package resolver

import "github.com/vikstrous/dataloadgen"

// agentResourceResolvers is the part of the Resolver the AgentResource resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type agentResourceResolvers struct{}

func (*agentResourceResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
