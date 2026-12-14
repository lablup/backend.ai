// Package workerhistory records the failures of the worker in transition_history
// (reconcile.FailureStore). Each record runs in its own transaction on the primary pool and
// has no condition on the state of the target. The actor is the actor of the context; the
// worker sets requestctx.WorkerActor.
//
// The row keeps the tried transition: from_state is the state when it was tried, to_state
// the state it tried to reach. A failure with the same phase, from_state, to_state and error
// code as the latest state row of the target raises attempts of that row
// (history.Writer.RecordFailure).
package workerhistory
