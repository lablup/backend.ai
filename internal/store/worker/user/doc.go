// Package workeruser is the store of the user Machine of the worker
// (`worker/machines/user`). It runs the transitions of lifecycle.OwnedTransitions on the
// users table and records them with history.Writer in the same transaction.
//
//   - BeginPurgeCandidates returns the deleted users whose purge is requested, and
//     BeginPurgeOwnedCandidates the ready ones, which an owner (the purge of the domain or the purge of the user's owner)
//     requested. Each leaves out a row whose last failure row of the phase begin_purge
//     is within the backoff.
//   - PurgeCandidates returns the purging users that no child names: a deployment or a deployment group the user owns, a session that is not finished, a personal project of the user, or a session group of the user that a replica group of another deployment names. The purge deletes the session groups, session templates, recipes, vfolder auto mounts, auto generated files and app config fragments of the user itself.
//   - BeginPurge and BeginPurgeOwned move the rows with one conditional UPDATE each and
//     return the moved ids. BeginPurgeOwned writes deleted_at too.
//   - Purge locks the purging rows of the batch, then reads which still have children, so a
//     child committed while it waited for the lock is seen. It deletes the others one by
//     one with row.Purge, which tears down their permission graph nodes.
package workeruser
