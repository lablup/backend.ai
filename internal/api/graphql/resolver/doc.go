// Package resolver holds the root GraphQL resolver, the resolver file of each entity
// (domain.resolvers.go, with its conversion code in domain.go), the Relay id, and the HTTP
// handler with the error presenter. An entity resolver calls the Ops interface that a field
// of Resolver holds. `node` and `nodes` (node.go) group the ids by type name and call the
// loader of the type in nodeLoaders, one entry per type that has a node (Domain and
// DomainContainerRegistry); an id of another type is null, an id that does not decode is
// an error, and `nodes` takes at most MaxNodes ids. It
// imports internal/domain, the generated executor in internal/api/graphql/gen,
// internal/api/compat, internal/api/domainapi, internal/api/pageinput and
// internal/api/rest/problem.
package resolver
