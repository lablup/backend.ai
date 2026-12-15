// Package workerimage is the store of the image Machine of the worker
// (`worker/machines/image`). It runs the transitions of lifecycle.Transitions on the images
// table and records them with history.Writer in the same transaction.
//
//   - BeginPurgeCandidates and PurgeCandidates return the images in the From of each
//     transition whose purge is requested, leaving out an image whose last failure row of the
//     phase of the transition (the last row of the phase after the last state change of the
//     image, with from_state and to_state the current state) is within the backoff. A failure
//     of another phase does not count.
//   - BeginPurge moves the deleted images whose purge is requested to purging with one
//     conditional UPDATE and returns the moved ids.
//   - Purge locks the purging images of the batch and deletes them one by one with row.Purge,
//     which tears down their permission graph nodes. The aliases, the resource limits and the
//     installed image relations of agents go with the row; a kernel, a kernel group and a
//     session profile keep no image. A row that refers to an image by a restricting foreign
//     key (a deployment revision preset) fails the delete with the foreign key violation each
//     attempt.
//   - The registry is not asked to delete the tag (UntagImage is a follow-up), and the owner purge of a namespace is not
//     handled here: the Machine has the two transitions of lifecycle.Transitions.
//   - The exponent of the backoff is capped at 30, so a target that failed many times does
//     not overflow the computation.
package workerimage
