// Package workerrevisioncontent is the store of the job that completes the content of the
// deployment revisions made before a revision held it (`worker/periodic/revisioncontent`, BEP-1110).
//
//   - Incomplete returns the revisions to complete after an id, in the order of the ids: those of
//     the deployments that are not ending, a model revision only once it has its ports.
//   - Complete writes the content of one revision in a transaction that locks its deployment and
//     then the revision. The values come from deployment.CompleteRevision with the session
//     profiles a replica of the deployment would read now. With no owner, project, domain or
//     resource group it reads none and records that as a success of the phase
//     `complete_content:<revision id>`.
//   - The mounts a revision has stay and are not checked. A mount of a profile is checked for the
//     owner of the deployment: the READ of the vfolder (UPDATE too for a read write mount) and
//     vfolder.CheckMount. One that does not pass is left out, and so is every one of an owner that
//     is gone or not ready. The left out mounts are recorded in the history of the deployment as
//     a success of that phase.
//   - A revision whose values cannot be stored, or are rejected by the database or a decoder
//     (db.ValueRejected), stays incomplete, and the reason is recorded as a failure of that
//     phase, which raises the attempts of its row when it is the same again. Another error is
//     returned and the next pass tries again.
package workerrevisioncontent
