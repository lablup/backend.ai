package resolver

import (
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/entitylabelapi"
)

// entityLabelResolvers is the part of the Resolver the EntityLabel resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders.
type entityLabelResolvers struct {
	// EntityLabels runs the operations of the EntityLabel.
	EntityLabels entitylabelapi.Ops
}

func (*entityLabelResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[entityLabelTypeName] = dataloadgen.NewLoader(r.entityLabelNodes, opts...)
}

// UseEntityLabels gives the resolver the Ops of the EntityLabels.
func (r *Resolver) UseEntityLabels(ops entitylabelapi.Ops) { r.EntityLabels = ops }
