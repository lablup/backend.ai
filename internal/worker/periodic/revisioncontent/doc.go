// Package revisioncontentjob is the periodic job of the worker that completes the content of the
// deployment revisions that are not complete. It runs under the lease `revision_content`.
//
// One pass reads the revisions to complete, Options.Batch at a time in the order of their ids,
// and completes each in a transaction of its own. A revision that fails does not stop the pass
// and is tried again by the next one. The store locks the revision, so two servers that complete
// one revision write it once.
//
// The job does not import the store, the database driver or `internal/routine`: it defines the
// interface of its store, and it implements the methods of a routine.
package revisioncontentjob
