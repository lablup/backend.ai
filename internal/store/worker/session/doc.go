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
// first agent of the resource group whose free quantity covers the session; the scheduling
// algorithm, the reservation that waits for a preemption and the preemption are not here.
package workersession
