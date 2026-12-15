package resolver

import "github.com/vikstrous/dataloadgen"

// sessionTemplateResolvers is the part of the Resolver the SessionTemplate resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type sessionTemplateResolvers struct{}

func (*sessionTemplateResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
