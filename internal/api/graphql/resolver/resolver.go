package resolver

import (
	"errors"

	"github.com/lablup/backend.ai/internal/api/domainapi"
	"github.com/lablup/backend.ai/internal/api/historyapi"
)

// Resolver is the root GraphQL resolver. A moved entity adds one Ops field here, a
// parameter of New, and its resolver file (<entity>.resolvers.go) reads it. `node` and
// `nodes` resolve the entities that have a node. Build it with New.
type Resolver struct {
	// Domains runs the operations of the domain.
	Domains domainapi.Ops
	// History runs the two searches of the transition history.
	History historyapi.Ops
	// Options are the settings of the resolver; the zero value is the default.
	Options Options
}

// New returns the Resolver. Every Ops is required: a resolver and `node` call it.
func New(domains domainapi.Ops, history historyapi.Ops) (*Resolver, error) {
	switch {
	case domains == nil:
		return nil, errors.New("resolver: the domain Ops is required")
	case history == nil:
		return nil, errors.New("resolver: the history Ops is required")
	}
	return &Resolver{Domains: domains, History: history}, nil
}
