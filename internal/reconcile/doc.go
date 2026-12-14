// Package reconcile holds the worker's Reconciler: the loop (Worker), the registration of
// the Machine of an entity (Register) and the contracts the loop calls. The triggers and
// the failure record are implemented in `store/worker/lease`, `store/worker/listen` and
// `store/worker/history`; the Machine of an entity is in `worker/machines/<entity>` and
// its store in `store/worker/<entity>`.
// A Korean version of this contract is in KNOWLEDGE.ko.md.
//
// Import rules: reconcile imports `domain/entity`, `domain/worker`, the standard library and
// `routine`. It does not import a store, a runtime implementation, an entity package, the
// DB driver or `database/sql` (`depguard`).
//
// Contract:
//
//   - A Machine handles one entity type. Candidates returns at most limit targets with a
//     request to handle and leaves out a target whose last failure, in its current state,
//     is within the Backoff. Current reads one row. Steps are the transitions of the
//     entity, one Step per transition.
//   - A Step runs one store operation under the lease and decides the Result from the fact
//     the operation returns. The store operation runs the lease term check, the lock of the
//     row in the state the transition leaves, the precondition, the effect and the record
//     of the successful transition in one transaction, and does not decide.
//   - Done: the transition finished. Stale: the store operation found no row in the state
//     the transition leaves, or the lease term changed; the loop treats it as a success and
//     reads the row again. Retry: the transition cannot run yet; the Step sets
//     Result.Failure.
//   - An error from a Step or an Action is an unexpected failure.
//   - The loop records Retry and an error through FailureStore in a separate transaction on
//     the condition of the lease term, and tries again after the Backoff; there is no
//     give-up. A repeated failure raises attempts of the last failure row. There is no
//     retry table.
//   - A write carries the lease: the store operation and FailureStore lock the lease row of
//     the same name and term until the commit, and a lost lease writes nothing. Release
//     keeps the row and sets `expires_at = now()` on the condition of the holder and the
//     term; a row of `leases` is never deleted, so the term only grows. Renew returns false
//     when the term changed, and the loop stops the Machines of that lease.
//   - Machines that use only the DB run under the lease `global`. A Machine that calls a
//     runtime environment runs under the lease of that environment (BEP-1087); it is added
//     with the runtime Machines.
//   - Listener.Listen returns a channel of Notification on a direct connection apart from
//     the pool. After it connects again it sends a Notification with Reconnected set.
//
// The loop runs four steps for one target:
//
//  1. Current. When there is no row or Desired is empty, the result is Done.
//  2. When a Step matches the row (State is From and Desired is Desired), Apply it. On
//     Done, go back to step 1, at most as many times as there are Steps. Stale is returned.
//     On Retry, go to step 3 when the current state has an Action, otherwise return the
//     Retry.
//  3. When the current state has an Action, the result of its Start is returned.
//  4. Otherwise the result is Done.
//
// Rules:
//
//   - The transition out of a state that has an Action checks in its transaction that the
//     work of that Action is finished; while it is not, the Step returns Retry.
//   - An Action starts the external work and does not wait for it to finish. Start runs
//     again on every check, so the external work must be idempotent. When an Action starts
//     after a Retry, the failure of the Retry is still recorded.
//   - Register returns an error when two Steps have the same (From, Desired), when two
//     Actions have the same state, when the entity type is already registered, or when the
//     Options are out of range.
//
// The loop: `NewWorker(cfg, deps)` returns a Worker, `Register(w, m, opts, actions...)`
// adds a Machine before Run, and Run runs the Worker until its context ends.
//
//   - Run takes the lease `global` and runs the Machines only while it holds it. It renews
//     the lease every third of the TTL. When Renew returns false or an error, or a routine
//     of the loop fails, the Machines stop, the lease is released and Run acquires it again
//     after a third of the TTL.
//   - Each Machine has a scan routine and Options.Workers work routines. The scan finds the
//     candidates when it starts, on a notification of its type, on a Reconnected
//     notification and every Options.PollInterval. A target is never handled by two
//     routines at once. A target that the scan finds while it is being handled is handled
//     once more after that, unless that run ended in a retry.
//   - The next attempt time after a failure is `updated_at + Base * 2^(attempts-1)`, at most
//     Max, of the last failure row. A target waits for the poll that follows that time.
//   - An error from a store call of the loop ends the term like a lost lease.
//   - Time comes from Deps.Clock (SystemClock in production). `NewWorker` returns an error
//     for an empty holder or a TTL that is not positive.
package reconcile
