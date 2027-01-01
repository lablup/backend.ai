// Package fake is an in-memory runtime of kernels, networks, app addresses, Gateway authentication and the images on
// the disk of the agents for tests and for a worker started without a real runtime. Requests are idempotent by
// name, except that a purge of an image already deleted answers No such image. A test changes
// what the runtime reports with the methods of Kernels, Networks, AppAddresses,
// GatewayAuths and Images. AppAddresses also takes endpoints and routes apart, on the same
// Services and routes. An app of a running kernel starts and stops; FailApp makes one answer a
// failure and HoldApps makes the calls wait. The runtime of the replica groups (ReplicaGroups)
// runs none: it rejects every apply and scale and observes every group as absent.
// MemoryReplicaGroups is the one that runs them in memory; contracttest checks it.
package fake
