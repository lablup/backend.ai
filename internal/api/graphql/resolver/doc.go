// Package resolver holds the root GraphQL resolver, the resolver file of each entity
// (domain.resolvers.go, with its conversion code in domain.go), the Relay id, and the HTTP
// handler with the error presenter. An entity resolver calls the Ops interface that a field
// of Resolver holds, and `node` and `nodes` read the entities that have a field. It
// imports internal/domain, the generated executor in internal/api/graphql/gen,
// internal/api/compat, internal/api/domainapi, internal/api/pageinput and
// internal/api/rest/problem.
package resolver
