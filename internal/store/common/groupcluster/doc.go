// Package groupcluster writes which cluster (execution environment) a resource group belongs to
// and the ordered node label values it selects there, in the transaction of the caller.
//
// A group has one cluster and a value of a cluster belongs to one group. A cluster without a node
// label key (`fake`) belongs to one group and has no values. A caller that writes the row of the
// cluster locks it first, then the group (Lock, Set); one that moves a group between clusters locks
// both first, in the order of their ids (LockClusters). A write that moves where the routes of
// app addresses go locks the groups (Lock, LockGroups) and then asks HaveIngressFrontends: a
// claim of an address holds its group. A first
// cluster of a group moves no route. The package decides no permission and records
// no audit entry.
package groupcluster
