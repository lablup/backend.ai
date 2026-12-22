// Package revisionportsjob is the periodic job of the worker that fills the ports and the health
// check of the model revisions that have none, from the model definitions the database holds
// (BEP-1104). It runs under the lease `revision_ports` (`reconcile.Worker.RegisterRoutine`).
//
// One pass reads every model revision with no port, Options.Batch at a time in the order of
// their ids, and fills each with deployment.ServingOf of its layers. A revision is left as it
// is when its definition can be in the model folder only, when the definition names no port, or
// when it is not valid. A health check that does not meet the rules is left out and the ports are
// filled. A pass logs the number of definitions that are not valid once, and each at debug; a
// failed write is logged and the pass goes on. Each pass reads the ones left again.
//
// The job does not import the store, the database driver or `internal/routine`: it defines the
// interface of its store, and it implements the methods of a routine.
package revisionportsjob
