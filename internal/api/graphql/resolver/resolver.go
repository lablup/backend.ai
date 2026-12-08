package resolver

import "github.com/lablup/backend.ai/internal/api/historyapi"

// Resolver is the root GraphQL resolver. A moved entity adds one Ops field here
// and its resolver file (<entity>.resolvers.go) reads it. No entity with a node has moved
// yet, so node and nodes find no node.
type Resolver struct {
	// History runs the two searches of the transition history.
	History historyapi.Ops
}
