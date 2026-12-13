// Package reconcile holds the contract of the worker's reconcile layer: the interfaces
// the loop calls and the types they exchange. It defines no loop, no store and no
// reconciler; the implementations live in the packages below it and in `store/postgres`.
// A Korean version of this contract is in KNOWLEDGE.ko.md.
//
// Import rules: reconcile imports `domain` and the standard library. It does not import
// a store, a runtime implementation, the DB driver or `database/sql` (`depguard`). Its
// subpackages (`reconcile/<entity>`) do not import each other (`siblingimport`).
//
// Contract:
//
//   - A Reconciler handles one entity type. Candidates returns at most limit targets that
//     need work and leaves out a row whose next attempt time has not come. Reconcile
//     handles one target under the lease and returns a Result.
//   - Done: the work is finished. Stale: the conditional update changed no row; the loop
//     treats it as a success and reads the row again. Retry: the loop records the Failure
//     through RetryStore, lengthens the interval and tries again; there is no give-up.
//   - An error from Reconcile is an unexpected failure. The loop records it as a failure
//     with no code and retries it.
//   - A write that records state carries the lease term as a condition; a lost lease
//     writes nothing. Release keeps the row and sets `expires_at = now()` on the condition of
//     the holder and the term; a row of `leases` is never deleted, so the term only grows.
//     Renew returns false when the term changed, and the loop stops the
//     reconcilers of that lease.
//   - Reconcilers that use only the DB run under the lease `global`. A reconciler that calls
//     a runtime environment runs under the lease of that environment (BEP-1087); it is
//     added with the runtime reconcilers.
//   - RetryStore.RecordFailure increases the attempt count, sets the next attempt time and
//     writes the failure history row in one transaction, on the condition of the lease
//     term. Clear removes the record of a target that succeeded, also on the condition of
//     the lease term; when the term has changed it removes nothing.
//   - Listener.Listen returns a channel of Notification on a direct connection apart from
//     the pool. After it connects again it sends a Notification with Reconnected set.
//
// Machine and Action: an entity with a state and a desired state declares its transitions
// (worker.Transition) and implements Machine in its store. `New` makes the Reconciler of
// a Machine. Reconcile of that Reconciler runs four steps for one target:
//
//  1. Current. When there is no row or Desired is empty, the result is Done.
//  2. When a transition matches the row (State is From and Desired is Desired), Apply it.
//     On Done, go back to step 1, at most as many times as there are transitions. Stale
//     is returned. On Retry, go to step 3 when the current state has an Action, otherwise
//     return the Retry.
//  3. When the current state has an Action, the result of its Start is returned.
//  4. Otherwise the result is Done.
//
// Rules:
//
//   - Apply checks the condition and runs the effect, the update (or the delete) on
//     `state = From` and the lease term, and the history row in one transaction. The
//     condition of a transition out of a state that has an Action includes that the work of
//     that Action is finished, checked in the same transaction; while it is not, Apply
//     returns Retry.
//   - An Action starts the external work and does not wait for it to finish.
//   - The loop owns the retry time: it records Result.Failure and schedules the next attempt
//     with backoff. An Action returns Retry to schedule the next check. Start runs again on
//     every check, so the external work must be idempotent.
//   - `New` returns an error when two transitions have the same (From, Desired) or when two
//     Actions have the same state.
//
// The constructors are added with the implementations (the loop, and the Machine
// reconciler):
//
//	NewWorker(cfg Config, deps Deps, reconcilers ...Registered)
//	New[S, D ~string](m Machine[S, D], actions ...StateAction[S, D]) (Reconciler, error)
package reconcile
