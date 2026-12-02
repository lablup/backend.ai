// Package resolver holds the root GraphQL resolver, the resolver file of each entity,
// the Service interface each entity resolver needs, the Relay id and the connection
// conversion, and the HTTP handler with the error presenter. It imports
// internal/domain, the generated executor in internal/api/graphql/gen,
// internal/api/compat, internal/api/pageinput and internal/api/rest/problem.
package resolver
