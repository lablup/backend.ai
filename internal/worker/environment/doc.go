// Package environment holds what the worker needs to run sessions on more than one execution
// environment (BEP-1099): the Environment that a runtime of one environment implements, the
// Factory that builds it from the registered row, the Registry of the runtimes built, the
// routers that give the session and network Machines one Runtime that dispatches by
// environment, and the node report the lease holder of an environment runs.
//
//   - Every call is routed by environment; nothing is broadcast. The session Machine
//     Runtime takes `session.KernelTarget` (the kernel name and its environment) and the
//     network Machine Runtime takes `network.Target` and `network.Request.EnvironmentID`, which
//     the stores fill: from the agent of the kernel, and for a network from the environment
//     stored on its row. The inner runtimes (`KernelRuntime`, `NetworkRuntime`) stay name-based.
//   - The default runtime is optional (`NewRegistry` takes a nil one). A request that names no
//     environment, in a worker with no default runtime, fails with `ErrNoDefault`, an error to
//     retry, and `Observe` leaves such a kernel or network out of the answer, so it is never read
//     as gone.
//   - The router groups the targets of `Observe` by environment and calls each runtime with its
//     own, in parallel. A group is left out of the answer, so its kernels are never taken for
//     absent, when its environment is not registered, is not built yet, has no default runtime to
//     answer, is a `Watcher` that is not synced (`Synced`), or fails. `Observe` fails only when
//     a call failed and no group answered.
//   - A session whose kernels span more than one environment cannot get a network: the network
//     Machine answers `Rejected` with `network.CodeMixedEnvironments`. A network is created only
//     when every kernel of its session has an agent, and the environment is then stored on the
//     network row; until then the create is retried with `network.CodeWaitingForPlacement`.
//     Purge and Observe use the stored environment.
//   - Each environment has a limit of concurrent calls (`Options.Concurrency`); a call waits
//     for a slot until its context ends.
//   - An Environment that is a `Watcher` has a routine that fills a cache (the Kubernetes runtime
//     answers `Observe` from it) and `Synced`, which is false until the cache is filled. The node
//     report job runs the routine on the server that holds the lease of the environment, keeps it
//     running while the environment is not synced (the report waits), and runs it again for the
//     environment that replaces it.
//   - The kernel Machine that observes an environment and the lease of that environment must be on
//     the same server: another server does not run the routine, so its `Observe` of that
//     environment is left out until it holds the lease. A deployment with more than one worker
//     server needs the cache to be shared; that is a follow-up.
//   - The node report runs only on the server that holds the lease of the environment
//     (`executionenvironment.LeaseName`). It writes through `agent.EnvironmentWrite` with the
//     term of the lease it was built for, so a write under an old term is rejected.
//   - The Syncer deletes the expired lease rows of the environments that no longer exist
//     (`SyncOptions.Leases`, the lease store); the api store does not touch `leases`.
//
// The Registry compares the `updated_at` of the row and of the credential to see a change,
// drops the credential material after the build, and calls `Environment.Close` when an
// environment is replaced or removed. The fake kind is built only when the worker allows it
// (`Options.Environments.AllowFake`).
//
// It imports `internal/domain` and `internal/reconcile`, and no machine, store or DB driver.
package environment
