package resolver

import (
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/registryapi"
)

// containerRegistryNamespaceResolvers is the part of the Resolver the ContainerRegistryNamespace resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders.
type containerRegistryNamespaceResolvers struct {
	// ContainerRegistryNamespaces runs the operations of the container registry namespace.
	ContainerRegistryNamespaces registryapi.NamespaceOps
}

// UseContainerRegistryNamespaces sets the operations of the container registry namespace.
func (r *Resolver) UseContainerRegistryNamespaces(ops registryapi.NamespaceOps) {
	r.ContainerRegistryNamespaces = ops
}

func (*containerRegistryNamespaceResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[containerRegistryNamespaceTypeName] = dataloadgen.NewLoader(r.containerRegistryNamespaceNodes, opts...)
}
