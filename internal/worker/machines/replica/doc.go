// Package replicamachine is the Machine of the replica. It runs the operations of
// `store/worker/deployment` through Store and decides the result of each row from the facts
// they return.
//
// Steps: begin_running (the session runs), fail_creating (the session ended before it ran),
// begin_terminating from creating and running (the group ends, the revision is no longer
// wanted, or the session ended) and finish_terminating (the session is gone).
//
// Action: terminate_session asks the session of a terminating replica to end.
package replicamachine
