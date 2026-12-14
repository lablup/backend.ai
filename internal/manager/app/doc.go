// Package app assembles the manager binary: it reads Options, completes them, builds
// the Server (connection pool, HTTP server) and runs it until the process is stopped.
//
// The order is Options.Complete, New, Start, Stop. Main drives it for cmd/manager.
// There is no DI library, no init registration and no global service: New receives
// everything through Completed and hands it down as arguments.
//
// Start assembles the server in this order, and no handler exists before the stores do:
//
//  1. New opens the connection pools. It reads nothing from the database.
//  2. Start reads the global singleton and builds the gate and the stores of the entities
//     that moved (stores.go: the pools, the gate, the audit recorder, the graph and history
//     writers and the write position recorder).
//  3. routes.go builds the REST handlers and the GraphQL resolvers from the stores, and the
//     router with the middleware around them (newHandler).
//  4. Start listens. Server.Handler returns nil before Start.
//
// A new entity adds the field of its store to stores and its constructor call to
// newStores, one line to restMounts (the Mount of its REST tag, given the store) and its
// store to the Resolver (a parameter of resolver.New) in executableSchema. A handler takes the finished store as an
// argument; do not build a handler before Start or hand it a store later.
//
// routes.go registers the REST tags and the GraphQL endpoint under /api; a path no
// registration covers answers 404. The write positions middleware reads the positions of
// the acting user on the primary pool, and only when a standby is configured.
//
// It may import the implementation packages, internal/assembly and the generated
// GraphQL executor. It does not import internal/worker or a reconcile store.
package app
