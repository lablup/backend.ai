package resolver

import "github.com/vikstrous/dataloadgen"

// imageResolvers is the part of the Resolver the Image resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type imageResolvers struct{}

func (*imageResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {}
