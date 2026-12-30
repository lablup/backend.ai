// Package replicamachine is the Machine of the replica. It runs the operations of
// `store/worker/deployment` through Store and decides the result of each row from the facts
// they return.
//
// Steps: begin_running (the session runs), fail_creating (the session ended before it ran),
// begin_terminating from creating and running (the group ends, the revision is no longer
// wanted, or the session ended) and finish_terminating (the session is gone).
//
// Actions: terminate_session asks the session of a terminating replica to end; observe_health
// reads the health of a running replica with a health check through Health and records it when
// it changed, which moves the traffic of the replica. A replica with no report keeps the health
// state it has. label_traffic (running and
// terminating) labels the Pod of a replica with whether it receives requests through Labels,
// outside a transaction and one replica at a time, each within the timeout the store gives,
// and records what was written. In a worker with no execution environment
// it runs for terminating replicas only and records them without a write.
package replicamachine
