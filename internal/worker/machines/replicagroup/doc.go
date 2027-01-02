// Package replicagroupmachine is the Machine of the replica group. It runs the operations of
// `store/worker/deployment` through Store and decides the result of each row from the facts
// they return.
//
// Steps: begin_deploying, finish_deploying, finish_rolling_back, begin_terminating and
// finish_terminating. In deploying, begin_terminating comes first, then finish_rolling_back.
//
// Actions: step (deploying) sets the next counts of the rolling deployment, align (ready) sets
// the counts of the primary group to the replica count, scale (deploying and ready) makes and
// ends the replicas to match the counts.
//
// With RunEnvironments, apply (deploying and ready) applies a group to the execution
// environment that places its replicas: its content, then its number. Such a group is marked
// with a runtime object, gets no session, has its replicas recorded by
// `periodic/observedreplicagroup` and is deleted by `periodic/releasedreplicagroup`.
//
// A ready group that runs as sessions in such an environment is applied the same way, with the
// number the surge leaves free of sessions (deployment.MigrationNumber), and with
// RunReplacements, replace_sessions (deploying and ready) ends its sessions as the replicas of
// the environment get ready (deployment.SessionReplacement). Until the environment accepts it,
// the sessions are scaled as before, and a rejection takes the mark back.
//
// Before a group is applied, its number is judged against the usage limits of the owner, the
// project and the domain and stored in replica_groups.approved_replica_count, the surge of a
// replacement included; the environment is scaled to the number without the surge. A number past
// a limit fails the apply with replica_group_limit; a revision applied already runs on, never with
// fewer replicas because an increase was refused. No apply sends a surge that the approved number
// does not hold.
//
// A marked group has no rolling step: its environment replaces the replicas. finish_deploying
// waits until the environment accepted the target, the replica count of its replicas serve and
// no replica of another revision runs.
package replicagroupmachine
