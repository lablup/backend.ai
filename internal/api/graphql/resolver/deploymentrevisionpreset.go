package resolver

import (
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/deploymentrevisionpresetapi"
)

// deploymentRevisionPresetResolvers is the part of the Resolver the DeploymentRevisionPreset resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders.
type deploymentRevisionPresetResolvers struct {
	// DeploymentRevisionPresets runs the operations of the DeploymentRevisionPreset.
	DeploymentRevisionPresets deploymentrevisionpresetapi.Ops
}

func (*deploymentRevisionPresetResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[deploymentRevisionPresetTypeName] = dataloadgen.NewLoader(r.deploymentRevisionPresetNodes, opts...)
}

// UseDeploymentRevisionPresets gives the resolver the Ops of the DeploymentRevisionPresets.
func (r *Resolver) UseDeploymentRevisionPresets(ops deploymentrevisionpresetapi.Ops) {
	r.DeploymentRevisionPresets = ops
}
