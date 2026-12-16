// Package workercontainerregistrynamespace is the store of the container registry namespace Machine of the worker
// (`worker/machines/containerregistrynamespace`). It runs the transitions of lifecycle.ReadyPurgeTransitions on
// the container_registry_namespaces table and records them with history.Writer in the same transaction.
//
//   - BeginPurgeCandidates and PurgeCandidates return the container registry namespaces in the From of each
//     transition whose purge is requested, leaving out a row whose last failure row of the
//     phase (the last row of the phase after the last state change, with from_state and
//     to_state the current state) is within the backoff. PurgeCandidates also leaves out a
//     row that an image still names.
//   - BeginPurge moves the ready container registry namespaces whose purge is requested to purging with one
//     conditional UPDATE and returns the moved ids.
//   - Purge locks the purging container registry namespaces of the batch, then reads which of them still have
//     children, so a child committed while it waited for the lock is seen. It deletes the
//     others one by one with row.Purge, which tears down their permission graph nodes. The
//     relations that refer to a row by a cascading foreign key go with it.
//   - RequestChildren sets desired_state purged on the children of a purging container registry namespace (see
//     the Machine) and wakes the Machine of their type after the commit.
//   - The exponent of the backoff is capped at 30.
//   - No call reaches an external registry: the purge deletes rows only.
package workercontainerregistrynamespace
