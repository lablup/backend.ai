// Package replicausage reads what the replicas that run without a session hold against the usage
// limits (BEP-1110). It is the one place of this computation: the session placement, the approval
// of a replica number and the usage queries read it, and none counts such a replica elsewhere (a
// kernel is a session replica or a session, never one of these).
//
// A replica group holds the larger of its approved_replica_count and its unfinished sessionless
// replicas (terminating ones included). Each slot holds the larger of the approved number times
// the request of the approved revision (the mark of the group, else the target, else the current
// revision) and the requests of the observed replicas by their own revisions. A group with no
// approval and no replica holds nothing. The package runs in the transaction of the caller,
// locks nothing and decides no permission.
package replicausage
