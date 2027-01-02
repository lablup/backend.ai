// Package workersession is the store of the Machines of the session and of the kernel
// (`worker/machines/session`): the candidate queries, the batch read of the current state and
// one operation for each transition, which runs in one transaction. A transition of a session
// moves its kernels, the allocations of the kernels and the quantities of the agents with
// it; a transition a report of the runtime causes moves a kernel, and the session follows in
// its own transition. The operations also write the history rows of the successes. They do not
// decide: the Machine decides the result of each row from the outcome.
//
// The resource policy, the allocation and the agent are read and written with the queries of
// this package, since the stores of those entities are not imported. The placement is the
// first alive agent of the resource group, of the architecture of the image, whose free quantity
// covers the session. For a kernel that asks for a GPU it is the first of those whose devices meet
// the requests (`store/common/devicecount`, `domain/gpufit`, BEP-1105): the device model and the
// memory of one device are recorded on the kernel, and whole devices settle cuda.mem by that
// memory. An agent with a node label value its group does not select is left out. The placements run one at a time under an advisory lock, each session in a
// savepoint that holds its reservation and its move, so the next session counts it against the
// limits and the capacity. The picked agent is locked and its resource group, `schedulable` and
// node label value are read again before anything is reserved on it; the candidates leave out a session that must wait for a limit or for
// an agent, and those whose GPU no agent has room for by the rule of the placement, reading at most
// 16 pages in one scan and going on from there in the next. The devices of the picked agent are read
// again under its lock. The devices of the agents are read in
// pages, in the order of FindAgents, until one fits: `Options.AgentPage` agents first, then each
// page twice the one before; the agents themselves are found in one query. A session that waits for the total of a slot in a policy stays a candidate. The
// scheduling algorithm, the reservation that waits and the preemption are not here.
//
// The store records why a pending session waits (`session_wait_reasons`, one row per session,
// `session.WaitKind`): the scan of the sessions to schedule for those it leaves out, and Apply
// for those the placement leaves pending. A row is written only when the reason differs, and a
// session that leaves pending loses it.
//
// ReplicaSessions makes and ends the sessions of the replicas of a deployment in the transaction
// of the caller (`workerdeployment.Sessions`; the package does not import it). It plans with the
// `domain/session` functions the API server's create uses and writes the session, its kernel
// groups, kernels, requested allocations, the node of the permission graph and the first history
// rows with the worker as the actor, and the user directories of the owner in the `.local` vfolders
// it mounts. It checks no permission (the deployment was made under the permission of its
// creator). It checks the resource policies against the pending sessions of the owners; the limits
// of the running sessions are kept by the scheduler. A request a rule refuses is a refusal, not an
// error. The API session create changes together with it. A kernel group with no startup command
// keeps the command of its image (`runs_image_command`, `image_command`), so a later scan of the
// image changes nothing of the session.
//
// ReplicaContents makes the content of the container of a replica an environment runs
// (`workerdeployment.ReplicaContents`) and no session. The URL and the access token of every
// component the deployment depends on are secrets of the container, by the names and the reading of
// the kernels of a session, and it answers Waiting while one of them is not known or a token cannot
// be decrypted: a name is not added to an applied revision. It makes the user directories the
// mounts of the revision need, sets the failed ones back to creating and answers Waiting, which
// names the code of a failure, until all are ready; their mounts are of the kind user-directory.
//
// RecordObservations records the GPUs of a report in `kernel_devices` in the same transaction: the
// devices of the agent of the kernel at the reported locations, all of them or none, so a later
// observation records the kernel whose device the agent does not hold yet. A record stays as it is,
// a replaced device included, unless the kernel is observed on another agent. The
// `device_model_id` and `device_memory` of a kernel recorded again are those of its devices, empty
// when they have several models or memories, or a model a merge put on them after the lock of the
// fill; a value an ended kernel has stays. A model a device gets later is filled after a node
// report (`store/worker/agent`). An ended kernel with no record is unknown
// (`session.KernelDeviceRecord`).
//
// The candidates of `create_kernels` leave out a session that mounts a `.local` vfolder of a
// project while the user directory of its user in it is not ready, and the transition `fail` also
// takes a session whose user directory is failed (`vfolder_user_directories`, BEP-1100).
//
// The transition `kernel_terminated` sets a ready user directory back to creating when a kernel of
// the session ended with the termination message of a mismatched user directory
// (`kernelentrypoint.MismatchPrefix`). It takes the kind alone from the message, which the user
// can write, and finds the directory by the user of the session and the mounts of the kernel. In
// the same transaction it clears the observation and ends the attempt of the earlier operation,
// so an old report does not make the row ready.
package workersession
