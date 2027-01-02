// Package workerrevisioncontent is the store of the job that completes the content of the
// deployment revisions made before a revision held it (`worker/revisioncontent`).
//
// Incomplete returns the revisions to complete after an id, in the order of the ids: those of
// the deployments that are not ending, a model revision only once it has its ports.
package workerrevisioncontent
