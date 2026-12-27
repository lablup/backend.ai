// Package workerproject is the store of the project Machine of the worker
// (`worker/machines/project`). It runs the transitions of lifecycle.OwnedTransitions on the
// projects table and records them with history.Writer in the same transaction.
//
//   - BeginPurgeCandidates returns the deleted projects whose purge is requested, and
//     BeginPurgeOwnedCandidates the ready ones, which an owner (the purge of the domain)
//     requested. Each leaves out a row whose last failure row of the phase begin_purge
//     is within the backoff.
//   - PurgeCandidates returns the purging projects that no child names: a deployment, a deployment group, a session, a vfolder, a model card or a network of the project, or a session group of the project that a replica group names. The purge deletes the session groups, session templates, recipes, vfolder auto mounts and auto generated files of the project itself.
//   - BeginPurge and BeginPurgeOwned move the rows with one conditional UPDATE each and
//     return the moved ids. BeginPurgeOwned writes deleted_at too.
//   - Purge locks the purging rows of the batch, then reads which still have children, so a
//     child committed while it waited for the lock is seen. It deletes the others one by
//     one with row.Purge, which tears down their permission graph nodes.
package workerproject
