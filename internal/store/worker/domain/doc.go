// Package workerdomain is the store of the domain Machine of the worker
// (`worker/machines/domain`). It runs the transitions of lifecycle.Transitions on the
// domains table and records them with history.Writer in the same transaction.
//
//   - BeginPurgeCandidates and PurgeCandidates return the domains in the From of each
//     transition whose purge is requested, leaving out a domain whose last failure row of the
//     phase of the transition (the last row of the phase after the last state change of the
//     domain, with from_state and to_state the current state) is within the backoff. A
//     failure of another phase does not count. PurgeCandidates also leaves out a domain
//     that a project, a user or a vfolder still names (a network belongs to a project).
//   - BeginPurge moves the deleted domains whose purge is requested to purging with one
//     conditional UPDATE and returns the moved ids.
//   - Purge locks the purging domains of the batch, then reads which of them still have
//     children, so a child committed while it waited for the lock is seen. It deletes the
//     others one by one with row.Purge, which tears down their permission graph nodes. The
//     relations that refer to a domain by a cascading foreign key go with the row; a row
//     that refers to it by a restricting foreign key fails the delete. A session, an
//     endpoint and the like belong to a project too and are left with it; a session
//     template of a user that moved to another domain is not, and its domain fails the
//     purge with the foreign key violation each attempt.
//   - The exponent of the backoff is capped at 30, so a target that failed many times
//     does not overflow the computation.
//   - A project and a user refer to the domain by a foreign key, so the lock holds back
//     their creation until the purge commits. A vfolder has no foreign key,
//     so one created after the read of the children is left with the name of a purged
//     domain.
package workerdomain
