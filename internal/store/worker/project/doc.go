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
//   - Purge locks the purging rows of the batch, then reads which still have children, so a
//     child committed while it waited for the lock is seen. It deletes the others one by
//     one with row.Purge, which tears down their permission graph nodes.
package workerproject
