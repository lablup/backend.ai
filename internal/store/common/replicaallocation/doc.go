// Package replicaallocation records and frees what a replica that runs without a session holds on
// its agent (BEP-1110), in the transaction of the caller: its rows of resource_allocations and
// kernel_devices and the used quantity of agent_resources.
//
// The free quantity of an agent and the GPU holds of store/common/devicecount count what is
// recorded, so no read adds the replicas itself. Both operations change a quantity once: a
// repeated record or free changes nothing.
//
// The caller does not call Record for a replica that ended. One transaction calls Record for the
// replicas of one agent only: a placement keeps the shared locks of several agents until its
// commit, so two agents locked in turn can deadlock. The agent of a replica with allocations does
// not change. The package decides no permission and records no audit entry.
package replicaallocation
