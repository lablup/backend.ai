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
// covers the session. The placements run one at a time under an advisory lock, each session in a
// savepoint that holds its reservation and its move, so the next session counts it against the
// limits and the capacity; the candidates leave out a session that must wait for a limit or for
// an agent. A session that waits for the total of a slot in a policy stays a candidate. The
// scheduling algorithm, the reservation that waits and the preemption are not here.
//
// The candidates of `create_kernels` leave out a session that mounts a `.local` vfolder of a
// project while the user directory of its user in it is not ready, and the transition `fail` also
// takes a session whose user directory is failed (`vfolder_user_directories`, BEP-1100).
package workersession
