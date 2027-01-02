// Package sessionmachine holds the Machines of the session and of the kernel. A session Step
// runs one operation of `store/worker/session` for rows and decides the result of each row from
// the facts the operation returns: a moved session is Done, a session that waits for a resource
// limit or for room on an agent is Wait, any other is Stale. A kernel Step moves a kernel when
// the runtime reported what the transition reads. The transition `fail` also moves a session that
// stayed in preparing or creating for longer than Options.WaitTimeout since its last state
// change; the history row of the failure holds the reason (`prepare_timeout`, `start_timeout`)
// with the wait reason of the kernel. The timeout does not take a session whose current kernels,
// at least one, are all in the state its next transition needs (`prepared` in preparing, `running`
// in creating). It also moves a session whose user, in a `.local` vfolder of
// a project the session mounts, has a user directory in the state failed (BEP-1100); the reason
// is the code and the message of the report of the Storage Proxy (`user_directory_failed` with
// none). create_kernels requests only a session whose user directory in each such vfolder is
// ready.
//
// The Actions start the external operations through Runtime and record the answers:
//
//   - prepare_kernels (preparing, `PrepareKernel` takes the whole kernel spec), create_kernels
//     (creating) and terminate_kernels (stopping, terminating) of a session. An
//     answer that gives up on a kernel is observed as failed and the Action returns Applied; a
//     failed call is a failure row and Retry.
//   - write_address (creating and running, the sessions whose main kernel runs) writes each
//     pending ingress frontend of an HTTP app through `appaddress.Writer`: one Service that selects
//     the main kernel, with the ports of every app of the session, and the HTTPRoute of the
//     frontend. The store registers both in `runtime_objects` before the write, under the lock of
//     the session. It runs only with an address writer (AddressActions). Retry when the cluster
//     could not be asked, Wait otherwise.
//   - observe of a kernel (preparing, creating, running, terminating) reads the report of the
//     runtime. Applied when an observed state changed, Done otherwise. A running or terminating
//     kernel the runtime does not know is observed as terminated once `ConfirmAbsent` confirms
//     it by a read that is not from a cache; a kernel that could not be read stays as it is and
//     is asked again after the poll interval. In preparing and creating, an
//     absent report is recorded only when it carries a wait reason. A kernel observed failed
//     is observed again only once it is terminating, so a rejected request keeps its reason until
//     the session ends it. The reason stays in the observations, and in the history row of `fail`
//     unless a termination or stop request comes first: the session then ends by that request.
//   - release_kernels of a kernel that is terminated and whose release is not recorded
//     (`kernels.released_at`) deletes, through `TerminateKernel`, what the kernel left (the Job,
//     the Pod, the Secret, the claim) once its session stops or ends or the kernel is of an earlier
//     generation, and records the release. The main kernel of a run (the kernels created together:
//     the first ones of the session, or those of one restart or start) is taken after the others of
//     the run are released; it then releases the run through `ReleaseSession`
//     (`KernelTarget.Run`), and is recorded only when that succeeded. A termination request that
//     succeeded records the release too (`terminate_kernels`), except that of a main kernel; the
//     transition that ends a kernel does not. While a log data source is registered, a kernel that
//     ended on its own (from creating or running, or with its session still desiring running, and
//     no force termination requested before it ended) is released only after the release grace of
//     the worker, counted from `kernels.terminated_at`, so the collector reads the last lines of
//     its Pod. The allocations of a kernel are freed by the transition that ends it, whatever the
//     release. The request succeeds for an object that is absent, and a kernel that was never
//     placed on an agent (`KernelTarget.NoAgent`) is recorded with no request. A create request
//     still being handled may make its object after the release is recorded; the runtime has it
//     deleted (the Kubernetes runtime makes the environ Secret its owner).
//
// The Runtime takes the environment of each kernel (`session.KernelTarget`), which the store
// reads from the agent of the kernel, so a call reaches only the runtime of that environment.
//
// Without a Runtime the Machines have no Actions: the reports come from the API.
package sessionmachine
