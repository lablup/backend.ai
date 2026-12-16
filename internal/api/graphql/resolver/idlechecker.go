package resolver

import (
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/idlecheckerapi"
)

// idleCheckerResolvers is the part of the Resolver the IdleChecker resolvers read: its Ops field
// and, in addNodeLoaders, its node loader.
type idleCheckerResolvers struct {
	// IdleCheckers runs the operations of the IdleChecker.
	IdleCheckers idlecheckerapi.Ops
}

func (*idleCheckerResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[idleCheckerTypeName] = dataloadgen.NewLoader(r.idleCheckerNodes, opts...)
}

// UseIdleCheckers gives the resolver the Ops of the IdleCheckers.
func (r *Resolver) UseIdleCheckers(ops idlecheckerapi.Ops) { r.IdleCheckers = ops }
