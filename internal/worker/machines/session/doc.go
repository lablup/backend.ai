// Package sessionmachine holds the Machines of the session and of the kernel. A session Step
// runs one operation of `store/worker/session` for rows and decides the result of each row from
// the facts the operation returns: a moved session is Done, a session that waits for a resource
// limit or for room on an agent is Wait, any other is Stale. A kernel Step moves a kernel when
// the runtime reported what the transition reads. The transition `fail` also moves a session that
// stayed in preparing or creating for longer than Options.WaitTimeout since its last state
// change; the history row of the failure holds the reason (`prepare_timeout`, `start_timeout`)
// with the wait reason of the kernel. It also moves a session whose user, in a `.local` vfolder of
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
//   - observe of a kernel (preparing, creating, running, terminating) reads the report of the
//     runtime. Applied when an observed state changed, Done otherwise. A running or terminating
//     kernel the runtime does not know is observed as terminated. In preparing and creating, an
//     absent report is recorded only when it carries a wait reason.
//   - release_kernels of a kernel that is terminated deletes, through `ReleaseKernel`, what a
//     kernel that ended by itself (not by a termination request) left (the Job, the Pod, the
//     Secret, the claim) once its session ends, and records `released` in the observation. The
//     PodGroup of the session goes only with a current-generation kernel of an ending session
//     (`KernelTarget.DeleteGroup`). A kernel that ended by a termination request is marked
//     released by the transition that ends it; one the runtime did not know is released too, as
//     the request succeeds for an object that is absent.
//
// The Runtime takes the environment of each kernel (`session.KernelTarget`), which the store
// reads from the agent of the kernel, so a call reaches only the runtime of that environment.
//
// Without a Runtime the Machines have no Actions: the reports come from the API.
package sessionmachine
