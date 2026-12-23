// Package modelmigrationjob is the periodic job of the worker that migrates the model
// deployments that are not migrated (BEP-1104): deployments with no owner that have a revision
// with a model column. It runs under the lease `model_migration`
// (`reconcile.Worker.RegisterRoutine`).
//
// One pass migrates every one of them, Options.Batch at a time in the order of their ids, each in
// a transaction of its own. One that fails is logged and the pass goes on; the next pass tries it
// again. A terminated deployment is migrated too, so it is read and purged as a model deployment.
// The ports and the health check of the revisions are filled by `worker/revisionports`.
//
// A deployment created with model columns after a pass is migrated by a later one.
//
// The job does not import the store, the database driver or `internal/routine`: it defines the
// interface of its store and implements the methods of a routine.
package modelmigrationjob
