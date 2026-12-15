package resolver

import (
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/loginclienttypeapi"
)

// loginClientTypeResolvers is the part of the Resolver the LoginClientType resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders.
type loginClientTypeResolvers struct {
	// LoginClientTypes runs the operations of the LoginClientType.
	LoginClientTypes loginclienttypeapi.Ops
}

func (*loginClientTypeResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[loginClientTypeTypeName] = dataloadgen.NewLoader(r.loginClientTypeNodes, opts...)
}

// UseLoginClientTypes gives the resolver the Ops of the LoginClientTypes.
func (r *Resolver) UseLoginClientTypes(ops loginclienttypeapi.Ops) { r.LoginClientTypes = ops }
