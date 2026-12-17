// Package environment holds what the worker needs to run sessions on more than one execution
// environment (BEP-1099): the Environment that a runtime of one environment implements, the
// Factory that builds it from the registered row, the Registry of the runtimes built, the
// routers that give the session and network Machines one Runtime that dispatches by
// environment, and the node report the lease holder of an environment runs.
//
//   - Every call is routed by environment; nothing is broadcast. The session Machine
//     Runtime takes `session.KernelTarget` (the kernel name and its environment) and the
//     network Machine Runtime takes `network.Target` and `network.Request.EnvironmentID`, which
//     the stores fill from the agent of the kernels. The inner runtimes (`KernelRuntime`,
//     `NetworkRuntime`) stay name-based. A nil environment goes to the default runtime.
//   - The router groups the kernels of `Observe` by environment and calls each runtime with its
//     own kernels, in parallel. An environment that is not registered or not built yet fails
//     only its own kernels with a retryable error; `Observe` leaves them out of the answer, so
//     they are never taken for absent. `Observe` fails only when no group answered.
//   - A session whose kernels span more than one environment cannot get a network: the network
//     Machine answers `Rejected` with `network.CodeMixedEnvironments`. A network created before
//     its kernels have an agent goes to the default runtime.
//   - Each environment has a limit of concurrent calls (`Options.Concurrency`); a call waits
//     for a slot until its context ends.
//   - An Environment that is a `Watcher` has a routine that fills a cache (the Kubernetes runtime
//     answers `Observe` from it). The node report job runs it on the server that holds the lease
//     of the environment, and runs it again for the environment that replaces it. Another server
//     does not run it, so its `Observe` of that environment fails with an error to retry until it
//     holds the lease.
//   - The node report runs only on the server that holds the lease of the environment
//     (`executionenvironment.LeaseName`). It writes through `agent.EnvironmentWrite` with the
//     term of the lease it was built for, so a write under an old term is refused.
//
// The Registry compares the `updated_at` of the row and of the credential to see a change,
// drops the credential material after the build, and calls `Environment.Close` when an
// environment is replaced or removed. The fake kind is built only when the worker allows it
// (`Options.Environments.AllowFake`).
//
// It imports the machines for their `Runtime` interfaces, and no store or DB driver.
package environment
