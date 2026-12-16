// Package retentionjob is the periodic job of the worker that deletes the records past their
// retention period. It runs under the lease `retention` (`reconcile.Worker.RegisterRoutine`).
//
// One pass reads the enabled policies, the least recently swept first. For each it deletes the
// records of its category that are past the retention period, Options.Batch rows at a time,
// and records last_swept_at when the whole category is done (retentionsweep.Result.Complete).
// A category the store does not sweep yet is skipped; one the store sweeps in part does not
// get last_swept_at. A pass stops when it has deleted Options.MaxRows rows (when set), the
// rows of every table counted, and the next pass continues. The failure of a category is
// logged and the pass goes on with the next. A disabled policy is never read.
//
// The job does not import the store, the database driver or `internal/routine`: it defines the
// interface of its store, and it implements the methods of a routine.
package retentionjob
