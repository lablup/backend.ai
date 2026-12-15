package resolver

import "github.com/vikstrous/dataloadgen"

// artifactRegistryResolvers is the part of the Resolver the ArtifactRegistry resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type artifactRegistryResolvers struct{}

func (*artifactRegistryResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
