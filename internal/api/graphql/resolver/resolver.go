package resolver

// Resolver is the root GraphQL resolver. A moved entity adds one Service field here
// and its resolver file (<entity>.resolvers.go) reads it. No entity has moved yet, so
// node and nodes find no node.
type Resolver struct{}
