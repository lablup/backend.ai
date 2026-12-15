package resolver

import "github.com/vikstrous/dataloadgen"

// deploymentRevisionPresetResolvers is the part of the Resolver the DeploymentRevisionPreset resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type deploymentRevisionPresetResolvers struct{}

func (*deploymentRevisionPresetResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
