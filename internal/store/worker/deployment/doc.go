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
//   - A write wakes the Machines of the other types after the commit.
//   - Sessions makes and ends the sessions of the replicas inside the transaction of the store.
//     Metrics and Routes are optional: an Action that needs one is served only when it is set.
//   - AutoScale reads the metric of the cooled rules of a deployment outside the transaction, in
//     order, until a rule changes the count. A rule whose metric cannot be read is skipped. A
//     deployment that no rule scaled and that had such a rule keeps its count and gets a failure
//     row (code metric_unavailable, the message of the error with no cause as the reason). After
//     a failure of the metric store itself the rest of the pass is not asked and fails with the
//     same reason.
//   - A replica gets its health_check object (the replica id as its name) when its session is
//     made. Nothing deletes the object yet: the purge of a replica must call
//     runtimeobject.Writer.PurgeTargets in its transaction, and a terminated replica keeps the
//     last health state it was observed in.
package workerdeployment
