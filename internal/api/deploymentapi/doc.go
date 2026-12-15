// Package deploymentapi is the contract between the API of the deployment and its store: the
// Ops interface that the REST handlers and the GraphQL resolvers call and the deployment store
// implements, the errors of the conversion of a request, and the message of an item of a
// partial bulk operation that failed. It imports internal/domain and
// internal/api/rest/problem.
package deploymentapi
