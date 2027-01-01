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
// Every other entity has a slot in its own file (<entity>.go, listed once in slots.go): the
// slot builds the store from storeDeps (the pipeline environment, the secret pool), mounts the REST
// tag and gives the resolver its Ops. Moving an entity changes its file and no central file.
// A handler takes the finished store as an argument; do not build a handler before Start or
// hand it a store later. A slot reads another slot's store with slotOf in its build (the other
// is built first) and lists requests that skip authentication in openPaths ("<METHOD> /api/..."). A store with a secret column takes it through storeDeps.secrets
// (secretcol.New(d.secrets, col)).
//
// `manager seed apply [dir]` (seedcmd.go, SeedMain) is a command beside the server, like
// `manager secrets`: it loads the files of <dir>/role_preset (default seeds/manager) with
// rolepresetstore.Store.Seed, then <dir>/app_config_definition and <dir>/app_config_allow_list
// with the Seed of the app config stores, then <dir>/metric_preset_category and
// <dir>/metric_preset with the Seed of the metric preset stores, and builds only those stores,
// from the same flags as the server.
//
// `manager migrate up` (migratecmd.go, MigrateMain) applies the migration files that are not
// applied to the database of the flags and prints them; a second run applies nothing.
// `manager token issue --user <email> --name <name> [--expires <duration>]` (tokencmd.go,
// TokenMain) issues a personal token (BEP-1093) through the user token store and prints the plain
// token alone on stdout; the database holds its hash only. Start authenticates with these tokens
// (middleware.BearerAuthenticator over the store of userTokenSlot) when Options.Authenticator
// is nil.
//
// metrictarget.go serves the metric targets of bare-metal agents (api/rest/metrictargets): the
// token of -metric-target-token-file, read by Complete, and the port of -agent-metric-port.
//
// routes.go registers the REST tags and the GraphQL endpoint under /api; a path no
// registration covers answers 404. The write positions middleware reads the positions of
// the acting user on the primary pool, and only when a standby is configured.
//
// It may import the implementation packages, internal/assembly and the generated
// GraphQL executor. It does not import internal/worker or a reconcile store.
package app
