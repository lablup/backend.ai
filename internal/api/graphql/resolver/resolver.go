package resolver

import (
	"errors"

	"github.com/lablup/backend.ai/internal/api/domainapi"
)

// Resolver is the root GraphQL resolver. A moved entity adds one Ops field here, a
// parameter of New, and its resolver file (<entity>.resolvers.go) reads it. `node` and
// `nodes` resolve the entities that have a field. Build it with New.
type Resolver struct {
	// Domains runs the operations of the domain.
	Domains domainapi.Ops
}

// New returns the Resolver. Every Ops is required: a resolver and `node` call it.
func New(domains domainapi.Ops) (*Resolver, error) {
	if domains == nil {
		return nil, errors.New("resolver: the domain Ops is required")
	}
	return &Resolver{Domains: domains}, nil
}
