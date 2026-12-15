package resolver

import "github.com/vikstrous/dataloadgen"

// artifactResolvers is the part of the Resolver the Artifact resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type artifactResolvers struct{}

func (*artifactResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {}
