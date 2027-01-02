// Package replicausage reads what the replicas that run without a session hold against the usage
// limits (BEP-1110). It is the one place of this computation: the session placement, the approval
// of a replica number and the usage queries read it, and none counts such a replica elsewhere (a
// kernel is a session replica or a session, never one of these).
//
// A replica group holds the larger of its approved_replica_count and its unfinished sessionless
// replicas (terminating ones included). Each slot holds the larger of the approved number times
// the request of the approved revision (the mark of the group, else the target, else the current
// revision) and the requests of the observed replicas by their own revisions. A group with no
// approval and no replica holds nothing.
//
// While a replica of another revision is replaced, also on a way back, each slot also compares
// that revision at max(observed, approved number less its surge) plus the surge of the approved
// one.
//
// While a group has unfinished replicas of sessions (its environment replaces them), it holds its
// approved number less those whose session is in a holding state, which the session limits count,
// and its sessionless replicas are not counted beside them; those of another revision than the
// approved one take places of that number and hold what their revision asks. The placement of a
// session of such a replica leaves out the one place it takes (Filter.Placing), and no more. The package
// runs in the transaction of
// the caller, locks nothing and decides no permission.
package replicausage
