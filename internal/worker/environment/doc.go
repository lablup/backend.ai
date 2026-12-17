// Package environment holds what the worker needs to run sessions on more than one execution
// environment (BEP-1099): the Environment that a runtime of one environment implements, the
// Factory that builds it from the registered row, the Registry of the runtimes built, the
// routers that give the session and network Machines one Runtime that dispatches by
// environment, and the node report the lease holder of an environment runs.
//
//   - A kernel request names its environment (`session.KernelRequest.EnvironmentID`). The
//     router sends the request to the runtime of that environment, and to the default
//     environment when it names none. An environment that is not registered is an error to
//     retry.
//   - A request that carries no environment (`TerminateKernel`, `Observe`, `PurgeNetwork`) goes
//     to every runtime: the requests are idempotent and a runtime that does not know the
//     object answers absent. `Observe` merges the answers, a known state over absent, and fails
//     when any runtime fails, so an absent answer of one runtime is never taken for the state of
//     a kernel of the runtime that did not answer.
//   - A network request names no environment yet, so `CreateNetwork` goes to the default one.
//   - Each environment has a limit of concurrent calls (`Options.Concurrency`); a call waits
//     for a slot until its context ends.
//   - The node report runs only on the server that holds the lease of the environment
//     (`executionenvironment.LeaseName`). It writes through `agent.EnvironmentWrite` with the
//     term of the lease it was built for, so a write under an old term is refused.
//
// It imports the machines for their `Runtime` interfaces, and no store or DB driver.
package environment
