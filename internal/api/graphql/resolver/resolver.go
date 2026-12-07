package resolver

import "github.com/lablup/backend.ai/internal/api/domainapi"

// Resolver is the root GraphQL resolver. A moved entity adds one Ops field here
// and its resolver file (<entity>.resolvers.go) reads it. `node` and `nodes` resolve
// the entities that have a field here.
type Resolver struct {
	// Domains runs the operations of the domain.
	Domains domainapi.Ops
}
