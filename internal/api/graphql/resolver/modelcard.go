package resolver

import (
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/modelcardapi"
)

// modelCardResolvers is the part of the Resolver the ModelCard resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders.
type modelCardResolvers struct {
	// ModelCards runs the operations of the ModelCard.
	ModelCards modelcardapi.Ops
}

func (*modelCardResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[modelCardTypeName] = dataloadgen.NewLoader(r.modelCardNodes, opts...)
}

// UseModelCards gives the resolver the Ops of the ModelCards.
func (r *Resolver) UseModelCards(ops modelcardapi.Ops) { r.ModelCards = ops }
