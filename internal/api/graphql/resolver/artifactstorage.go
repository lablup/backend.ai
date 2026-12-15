package resolver

import "github.com/vikstrous/dataloadgen"

// artifactStorageResolvers is the part of the Resolver the ArtifactStorage resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type artifactStorageResolvers struct{}

func (*artifactStorageResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
