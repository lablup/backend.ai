// Package workerproject is the store of the project Machine of the worker
// (`worker/machines/project`). It runs the transitions of lifecycle.OwnedTransitions on the
// projects table and records them with history.Writer in the same transaction. It ends
// deployments and sessions through Deployments and Sessions, which the worker assembly gives.
//
//   - BeginPurgeCandidates returns the deleted projects whose purge is requested, and
//     BeginPurgeOwnedCandidates the ready ones, which an owner (the purge of the domain)
//     requested. Each leaves out a row whose last failure row of the phase begin_purge
//     is within the backoff.
//   - PurgeCandidates returns the purging projects that no child names: a deployment, a deployment group, a session, a vfolder, a model card or a network of the project, or a session group of the project that a replica group names. The purge deletes the session groups, session templates, recipes, vfolder auto mounts and auto generated files of the project itself.
//   - BeginPurge and BeginPurgeOwned move the rows with one conditional UPDATE each and
//     return the moved ids. BeginPurgeOwned writes deleted_at too.
//   - RequestChildren asks the end or the purge of the children of a purging project, and
//     RequestChildrenCandidates returns the projects it would change. Every write reads that the
//     project is purging and its purge requested. In separate transactions, in this order: the
//     deployment groups and each deployment are asked to terminate (the components of an
//     unfinished group are left to the group), then the sessions without a force (those of the
//     replicas of an unfinished deployment are left to it), the networks are asked to purge,
//     the model cards of the project are deleted with their nodes, and the ready, failed and
//     deleted vfolders that no model card names are asked to purge (a creating one once its
//     creation ends). What is requested already is not written again.
//   - DeleteDeployments deletes the ended rows of a purging project, Options.DeleteBatch a
//     transaction until a batch deletes nothing: the deployments, then the deployment groups.
//     Every lock and write reads that the project is purging and its purge requested. A
//     deployment is deleted once it is terminated, has no ingress, the app Service of each of
//     its replica groups is recorded as deleted in runtime_objects (kind `app_service`), it
//     is not a component of an unfinished group and the fair share observation has no replica of
//     it to record (ObserveTerminatedReplicas of the fair share store). It goes with those records, its session groups
//     and the permission graph nodes of both; a replica group may have no session group. The
//     deployment rows are locked before their replica groups, both in the order of the ids, and
//     the condition is read again under the locks. A terminated group goes with the access
//     tokens of its dependencies and its node. Then an ended deployment with an ingress no
//     release was asked for is released with ingressclaim.Writer.ReleaseTarget, one a
//     transaction, and deleted by a later call. It deletes no runtime object of an environment:
//     `worker/periodic/releasedfrontend` does.
//   - DeleteDeploymentsCandidates returns the projects DeleteDeployments would change.
//   - RequestChildren and DeleteDeployments write the completion row of their phase for a
//     project whose last row of the phase is a failure, once all of its transactions committed.
//     A call that returns an error after a commit wakes the project Machine.
//   - Purge locks the purging rows of the batch, then reads which still have children, so a
//     child committed while it waited for the lock is seen. It deletes the others one by
//     one with row.Purge, which tears down their permission graph nodes.
package workerproject
