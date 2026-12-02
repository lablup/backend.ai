// Package app assembles the manager binary: it reads Options, completes them, builds
// the Server (connection pool, HTTP server) and runs it until the process is stopped.
//
// The order is Options.Complete, New, Start, Stop. Main drives it for cmd/manager.
// There is no DI library, no init registration and no global service: New receives
// everything through Completed and hands it down as arguments.
//
// routes.go registers the REST tags and the GraphQL endpoint under /api; a path no
// registration covers answers 404.
//
// It may import the implementation packages, internal/assembly and the generated
// GraphQL executor. It does not import internal/worker or a reconcile store.
package app
