package resolver

import (
	"errors"

	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/registryapi"
)

// containerRegistryNamespaceResolvers is the part of the Resolver the ContainerRegistryNamespace resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders.
type containerRegistryNamespaceResolvers struct {
	// Namespaces runs the operations of the container registry namespace. Set it with
	// WithNamespaces.
	Namespaces registryapi.NamespaceOps
}

// WithNamespaces sets the operations of the container registry namespace. The ops are required.
func (r *Resolver) WithNamespaces(namespaces registryapi.NamespaceOps) error {
	if namespaces == nil {
		return errors.New("resolver: the container registry namespace Ops is required")
	}
	r.Namespaces = namespaces
	return nil
}

func (*containerRegistryNamespaceResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[containerRegistryNamespaceTypeName] = dataloadgen.NewLoader(r.containerRegistryNamespaceNodes, opts...)
}
