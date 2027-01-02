// Package workerdeployment is the store of the deployment, replica group and replica Machines
// of the worker (`worker/machines/deployment`, `replicagroup`, `replica`). It runs their
// transitions and Actions on the deployments, replica_groups and replicas tables and records
// them with history.Writer in the same transaction.
//
//   - Each Step has one query that serves its candidates (ids NULL, the backoff of its phase,
//     a limit) and the check inside the transaction of its move (the locked ids, no backoff).
//     The states are literals, so the partial indexes of the state serve them.
//   - A move locks the rows, checks the condition of its phase again in a later statement,
//     writes the effect and records the change once. A force ends the replica groups, the
//     replicas and the sessions of the deployments in the same transaction.
//   - A write wakes the Machines of the other types after the commit; a move of a deployment or
//     of a replica also wake the deployment groups.
//   - ComponentDeployments makes and ends the deployments of the components of the deployment
//     groups in the transaction of their store. It claims the frontends of the stored list in
//     the order of their group ids, and refuses a component with a port its revision does not
//     have as an HTTP port or a group the domain and the project do not both allow.
//   - Sessions makes and ends the sessions of the replicas inside the transaction of the store
//     (`workersession.ReplicaSessions`). After the commit the store wakes the Machines of the
//     sessions for the sessions a scale made, also in a group that was refused after it made one,
//     and the Machines of the networks and the user directories the creations report. A scale
//     locks the owners of every group that creates a replica once, sorted, before it creates.
//     A revision with a runtime variant and no port, which main made and the revision ports job
//     has not filled, gets no new replica; the replicas it has stay. While the target revision is
//     one, the replicas of the current revision are not stopped down to less than the replica count.
//     Metrics is optional: the Action that needs it is served only when it is set.
//   - A replica group an execution environment runs is applied again when its content or its number
//     changes, when an access token or an address of a dependency changes (a hash of the ids of their
//     rows and the URLs, no token) and after Options.ApplyRecheck. A group that waits gets a
//     failure row and is tried again after its backoff, at once after a change of the deployment
//     or of a token or an address it depends on. An applied group whose content is held back still
//     gets a number on the applied revision (deployment.PlanNumber): it goes down, also while
//     another revision is the target, and up to the approved one, or above it within the usage
//     limits while it only waits. A revision other than the target that is refused or waits is
//     left out.
//   - A replica records whether its revision had ports when it was made (`ports_declared`). The
//     live replicas that did not and whose revision has ports are replaced while the group has no
//     target revision (deployment.PlanReplace): by the rolling settings of the deployment, the
//     default ones for another strategy, so that the serving replicas stay at the count less
//     max_unavailable or more. When both counts are 0 after rounding, max_unavailable is 1.
//     A group that waits for the new replicas is not a scale candidate.
//   - A replica of the current revision that is lost while the group deploys is not made again.
//     The next rolling step counts it as gone and goes on from the live replicas.
//   - The session of a replica takes the environment variables of its revision without the names
//     no kernel takes (resourceopts.SplitEnviron), which only a revision main made has. The
//     revision keeps them; a warning names them without their values.
//   - AutoScale reads the metric of the cooled rules of a deployment outside the transaction, in
//     order, until a rule changes the count. A rule whose metric cannot be read is skipped. A
//     deployment that no rule scaled and that had such a rule keeps its count and gets a failure
//     row (code metric_unavailable, the message of the error with no cause as the reason).
//   - The metric store is marked down by a failure to reach it only: no request, no answer
//     (a timeout too), a 5xx other than 503 (501 too), or no store configured. The rest of the pass is
//     then not asked: a rule that would have been asked fails with the same reason, a rule with a
//     missing preset or a preset with no target type fails with its own, and a deployment an
//     earlier rule already scaled is not touched. A refused query (4xx), an answer too large or
//     not readable, an error status and a 503 (the query timeout of Prometheus) fail that rule
//     only. A timeout while the body is read is an answer that cannot be read: it fails that rule
//     only. A 4xx that is a setting error (401, 403, 404) fails that rule only, and each pass
//     asks again after the backoff.
//   - A timeout can be a store that is down or one heavy query; the pass treats it as
//     the store being down.
//   - A transaction that changes the replica groups of a deployment or their ratio makes its
//     ingress frontends pending (ingressclaim.Writer.Pend), and so does one that changes which
//     replicas of a deployment with a target replica group take traffic. It pends once, for every
//     deployment it changed, after its other writes, so the frontends are the last rows it locks.
//     A forced termination (ForceGroups) does not pend them.
//   - While an ingress frontend of a deployment is pending, its ratio does not move on and the
//     replica group a rollout dropped, after a switch or a rollback, does not begin to
//     terminate. A failed or releasing frontend is not waited for, nor is a terminating
//     deployment, nor a pending frontend that has no URL and that, written again
//     Options.AddressRecheck after it was pended, still has no ext_authz settings or no status
//     of Envoy Gateway. A ratio that moved past such a frontend has no traffic_applied_at: the
//     step interval counts from the later of its write and the last change of the state of a
//     frontend that is not pending. The first write of the ratio, record of an address or release of a frontend that
//     leaves none pending sets traffic_applied_at; the step interval of canary counts from it. Rolling moves no ratio and waits
//     for the traffic labels alone. deploying_timeout_seconds does not roll back a deployment
//     whose target group became the primary one, and a rollback waits for the frontends too.
//   - An address is read right before its write and compared with what is read again under the
//     locks of its record, the deployment then its frontends: a change, or another writer, leaves
//     the frontend pending. An applied record clears the previous address and gives up its name
//     and port (ingressclaim.Writer.ClosePrevious). A record that changes the URL the deployment shows wakes the deployment group Machine.
//   - A replica gets its traffic_label object (the replica id as its name) at the first record of
//     the label of its Pod, and the transaction that moves it to terminated deletes it. The record
//     is what was written, so a replica whose traffic differs from it is labelled again.
//     A replica with a live session that has no record is labelled too, but a running one that
//     takes no traffic: its Pod was never labelled. Each replica is read
//     again right before its write and recorded right after it. A write is recorded as writing
//     (receiving) or writing_not_receiving before the call, so a worker that stops after the
//     write and before the record leaves the replica a candidate, also when its traffic has
//     returned to what it was. The other label is not written until the write is confirmed or
//     two times Options.LabelTimeout passed, so a late write does not undo it. A write is
//     recorded only while the object has the value and time of its own mark, so a worker that
//     lost the lease does not overwrite the mark of the next one.
//   - The session of a terminating replica is asked to end when the grace period of its revision
//     passed since the later of the move and the record of not_receiving, so a replica whose label
//     is not written is not ended. A label that has failed for Options.LabelGiveUp, from the first
//     failure, counts as written then: an execution environment that stays unreachable does not
//     hold the replica. A replica that never ran ends at once.
//   - A replica gets its health_check object (the replica id as its name) when its session is
//     made, and the transaction that moves it to terminated deletes the object.
//   - The observed_state of the object is written only when the health read differs from it or
//     the traffic of the replica does. A
//     running replica of a revision with a health check takes traffic while that state is
//     healthy, and none before its first report; a replica with no report keeps what it has.
//     The change of the state moves the traffic in the same transaction and wakes the replica
//     group, replica, deployment and deployment group Machines.
//
// # Replicas of the groups an environment runs
//
// A replica with a runtime id has no session: the steps that read sessions leave it, and
// RecordObservation writes it from what its environment reports. The replicas of a group are
// read with no lock, and only the ones a report changes are written, one transaction per replica
// under the lock of its group, with its allocation, its health and its history. A terminated
// replica does not come back, a terminating one does not run again, and a replica written after
// the environment was asked is left. Every write to terminated sets terminated_at and frees.
// The health of a replica is its reported readiness, only for a revision with a health check.
// The replicas of a group end when its deletion is confirmed or its environment is deleted, and
// nothing is recorded for a group with no mark.
// A replica missing from the reports ends only once the job says it stayed missing, and one with
// no record that ended long ago is not added.
//
//   - A marked group takes no rolling step. It is applied with the count of the deployment while
//     it is the primary group (not a blue_green or canary one that has a target group) or a target
//     group that has no current revision yet, so a change of the count reaches it.
//   - Its deploying state ends once the mark holds the target the environment accepted, the count
//     of running, active replicas of that revision is reached and no replica of another revision is
//     creating or running. Without the accepted target, replicas of an earlier apply would end it.
//     A terminating replica is not waited for. It does not end while an apply has no recorded
//     result or a deletion is asked.
//   - No apply sends a surge that the approved number does not hold: a group that replaces
//     nothing, and a way back whose surge the usage limits refused, send none.
//   - A mark is due, outside the backoff of the apply, when what is wanted changed, when its
//     deletion was asked or when an apply began whose result is not recorded.
//   - A rolling rollback drops the target, so the ready group applies the current revision again.
//     A ready group with no revision (a first deployment that rolled back) is deleted from its
//     environment like an ended one, and loses its mark.
//   - A group receives requests when it has a running, active replica, whoever runs it.
//
// A ready group with replicas of sessions in an environment that places its replicas is applied
// with the number the surge leaves free of them, and approved_replica_count stays its number.
// Until the environment accepts it its sessions are scaled as before: a refusal before the call
// leaves no mark, a rejection takes the mark back (after WithdrawWait when an earlier answer is
// unknown), and an unknown answer keeps it. While sessions remain the number never goes below what
// the environment may run, and with no surge a new revision waits for the sessions to end. After that
// ReplaceSessions ends the replicas of sessions as the replicas of the environment get ready.
package workerdeployment
