// Package resolver holds the root GraphQL resolver, the resolver file of each entity
// (domain.resolvers.go, with its conversion code in domain.go), the Relay id, and the HTTP
// handler with the error presenter. An entity resolver calls the Ops interface that a field
// of Resolver holds. `node` and `nodes` (node.go) read through DataLoaders
// (github.com/vikstrous/dataloadgen), one per type that has a node in newLoaders (Domain,
// DomainContainerRegistry, Session, Kernel and KernelGroup), and `Domain.containerRegistries` reads through a loader keyed by the
// parent and the arguments (registry_lists.go). NewHandler creates the loaders for each request and puts them in the
// context, so every `node` and `nodes` field of the request reads a type in one bulk read; an
// id of another type is null, an id that does not decode is an error, `nodes` takes 1 to
// MaxNodes ids, and Options.NodeWait is the wait for more ids. It
// imports internal/domain, the generated executor in internal/api/graphql/gen,
// internal/api/compat, internal/api/domainapi, internal/api/pageinput and
// internal/api/rest/problem.
package resolver
