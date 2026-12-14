// Package workerhistory records the failures of the worker in transition_history
// (reconcile.FailureStore): the failures of a Step that did not commit. Each call writes its
// records in one transaction of its own on the primary pool and has no condition on the
// state of the target. The actor is the actor of the context; the
// worker sets requestctx.WorkerActor.
//
// The row keeps the tried transition: from_state is the state when it was tried, to_state
// the state it tried to reach. A failure with the same phase, from_state, to_state and error
// code as the latest state row of the target raises attempts of that row
// (history.Writer.Record).
package workerhistory
