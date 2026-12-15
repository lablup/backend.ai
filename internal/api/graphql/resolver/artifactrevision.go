package resolver

import "github.com/vikstrous/dataloadgen"

// artifactRevisionResolvers is the part of the Resolver the ArtifactRevision resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type artifactRevisionResolvers struct{}

func (*artifactRevisionResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
