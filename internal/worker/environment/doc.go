// Package environment holds what the worker needs to run sessions on more than one execution
// environment (BEP-1099): the Environment that a runtime of one environment implements, the
// Factory that builds it from the registered row, the Registry of the runtimes built, the
// routers that give the session and network Machines one Runtime that dispatches by
// environment, and the node report the lease holder of an environment runs.
//
//   - A kernel call is routed by environment; nothing is broadcast. The session Machine Runtime
//     takes `session.KernelTarget` (the kernel name and its environment), which the store fills
//     from the agent of the kernel. The inner runtimes (`KernelRuntime`, `NetworkRuntime`) stay
//     name-based, except `KernelRuntime.ReleaseSession`, which takes one run of a session
//     (`entity.SessionRun`).
//   - `Environment.ReplicaGroups` runs the replica groups of deployments and
//     `Environment.Capabilities` says what the environment can do. No router or Machine calls
//     them yet, and no environment runs a replica group.
//   - An app address (BEP-1092) is written through `Environment.Addresses` of the environment of
//     the deployment, the endpoint and then the route (BEP-1110), and the replicas are labelled
//     through `Environment.AppAddresses`. `AppAddressRouter` takes that environment with each
//     call. A written route is read with `ObserveRoutes`, which fails while the environment is
//     not synced: the writer then records nothing of the write, asking `Synced` first.
//   - The authentication of a Gateway (BEP-1092) is written through `Environment.GatewayAuths`
//     of the environment of the Gateway. No router dispatches it.
//   - The start and stop of an app go through `AppRouter` to `KernelRuntime.StartApp` and `StopApp`
//     of the environment the call names. They take no slot of Options.Concurrency: the runtime
//     limits them, so that apps that do not answer do not keep kernels from being created.
//   - A network is made in every environment, because a network is a project entity that exists
//     before any session or kernel (a session attaches only a ready network). `Apply` and
//     `Delete` of the router go to every environment and to the default runtime if any, in
//     parallel and within the limit of each environment. The result of each environment is
//     independent: one that fails or is not synced does not stop the others, and the next call asks
//     every environment again (`Apply` is idempotent). `Observe` sums the environments that
//     answered up in one report: created when every one has the network, absent when every one
//     reports it absent and none is missing, partial when some have it, failed when one says so.
//     The network is ready once every environment that answered has created it and at least one
//     has; an environment that did not answer is left to the repair. The purge is strict: the
//     network is deleted only once every registered environment reports it absent.
//   - A registered environment that is unavailable (its credential cannot be decrypted) or failed
//     to build is kept in the registry as a placeholder with no runtime. The router knows it
//     exists: it is not asked for a create, it fails a purge call so the purge waits until the
//     environment is fixed or removed, and it leaves the network without an absent report. A
//     kernel of it fails with an error to retry. An environment removed from the registry does not
//     block, and what it holds stays there (a follow-up). `Reapply`, which the network
//     Machine runs on a ready network, applies it to every environment that answers: it is created
//     in the ones that lack it (an environment added later, a deleted Service), its objects are made
//     what the request says (the allowed scope) and it never moves out of ready. A
//     worker with no built environment and no default runtime makes the create wait
//     (`ErrNoEnvironment`, also when every registered environment is a placeholder; a purge then
//     waits for them) and a purge done when no environment is registered. A network waits with
//     the create timeout counted from its runtime object, so a worker that was down past the
//     timeout can time out a network whose object exists. Before the first load (`Registry.Loaded`) the network
//     Machine runs no Action.
//   - The default runtime is optional (`NewRegistry` takes a nil one). A kernel call that names no
//     environment, in a worker with no default runtime, fails with `ErrNoDefault`, an error to
//     retry, and `Observe` leaves such a kernel out of the answer, so it is never read as gone.
//   - The router groups the kernels of `Observe` by environment and calls each runtime with its
//     own, in parallel. A group is left out of the answer, so its kernels are never taken for
//     absent, when its environment is not registered, is not built yet, has no default runtime to
//     answer, is a `Watcher` that is not synced (`Synced`), or fails. `Observe` fails only when
//     a call failed and no group answered.
//   - Each environment has a limit of concurrent calls (`Options.Concurrency`); a call waits
//     for a slot until its context ends.
//   - An Environment that is a `Watcher` has a routine that fills a cache (the Kubernetes runtime
//     answers `Observe` from it) and `Synced`, which is false until the cache is filled. The
//     routine only reads. `Watches` runs it on every server, whoever holds the lease of the
//     environment: every `NewWatches` interval it starts the watch of a new environment, starts
//     again that of a replaced one and stops that of a removed one, none waiting for another. A
//     watch that fails runs again with a backoff.
//   - A cache may be behind, as after its watch lost the cluster. An absence that would end a
//     kernel is confirmed with `KernelRuntime.ConfirmAbsent`, and one that would end a replica
//     with `ReplicaGroupRuntime.ConfirmAbsentReplicas`, and one that would record a group as
//     deleted with `ReplicaGroupRuntime.ConfirmAbsentGroup`. All read the environment itself.
//   - The Machines and jobs that observe an environment therefore answer on the server that runs
//     them. An `Observe` leaves out, or fails for a replica group, while the watch of that server
//     is not synced, and `Options.UnsyncedWarnAfter` makes it log a warning when that lasts.
//   - A Watcher that is a `ChangeSource` tells which targets changed and when its cache was just
//     filled. `Watches` passes these to its `ChangeSink` as `executionenvironment.Change` hints,
//     which may be lost or repeated. Each server gets the hints of its own watch, for the
//     Machines it runs. It sets them before it runs the routine.
//   - An Environment that is a `Maintainer` has a routine that writes objects of its own to the
//     environment. The node report job runs it on the server that holds the lease, and runs it
//     again for the environment that replaces it.
//   - The cost of the watches grows with the servers: each server holds its own watch
//     connections and cache of every environment.
//   - The node report runs only on the server that holds the lease of the environment
//     (`executionenvironment.LeaseName`). It writes through `agent.EnvironmentWrite` with the
//     term of the lease it was built for, so a write under an old term is rejected.
//   - Once every node is reported, the node report marks the node of each applied report with the
//     ids of the agent and of its resource group in the DB and with whether the agent takes new
//     work (`Environment.LabelNode`), so that a slow or refused label delays no report. A failure is
//     logged once for each node and reason.
//     The labels of one pass take `NodeOptions.LabelTimeout` at most, and the next pass goes on
//     from where it stopped.
//   - The Syncer deletes the expired lease rows of the environments that no longer exist
//     (`SyncOptions.Leases`, the lease store); the api store does not touch `leases`.
//   - The Syncer records the capabilities of a runtime once after its build, and again after a
//     write that failed (`SyncOptions.Capabilities`); the api store reads them.
//
// The Registry compares the `updated_at` of the row and of the credential, and the resource group of
// an environment without a node label key, to see a change and
// drops the credential material after the build. Only the removal of a row closes a runtime
// (`Environment.Close`), and one that a new build replaces: a row that cannot be loaded
// (`Registration.Unavailable`) or built keeps the runtime it has. The fake kind is built only when
// the worker allows it (`Options.Environments.AllowFake`).
//
// It imports `internal/domain`, `internal/reconcile`, `internal/routine` and the fake runtime,
// and no machine, store or DB driver.
package environment
