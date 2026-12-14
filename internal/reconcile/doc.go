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
//     entity, one Step per transition. A Machine and its Steps do not see the lease.
//   - A Step runs one store operation and decides the Result from the fact the operation
//     returns. The store operation runs the lock of the row in the state the transition
//     leaves, the precondition, the effect and the record of the successful transition in
//     one transaction, and does not decide.
//   - Done: the transition finished. Stale: the store operation found no row in the state
//     the transition leaves; the loop treats it as a success. Retry: the transition cannot
//     run yet; the Step sets the phase, the code and the message of Result.Failure, and the
//     loop sets its State to the state the Step was tried in and its To to the to_state of
//     the transition (Desired when it removes the row).
//   - An error, a panic or an unknown Result kind of a Step is an unexpected failure: the
//     loop handles it as a Retry with no code.
//   - The loop records a Retry through FailureStore in a separate transaction and tries
//     again after the Backoff; there is no give-up. A repeated failure raises attempts of the last failure row. There is no
//     retry table. An error or a panic of Candidates or Current is logged, not recorded.
//   - The lease decides which server runs the Machines; it does not fence the writes. The
//     Machines of a server that lost the lease can run until they stop after the expiry. A
//     store operation applies a transition once by the lock of the row in the From state.
//     A late failure row does not delay a target, since the Backoff uses only a last
//     failure row whose from_state is the current state.
//   - Release keeps the row and sets `expires_at = now()` on the condition of the holder
//     and the term; a row of `leases` is never deleted, so the term only grows.
//   - Machines that use only the DB run under the lease `global`. A Machine that calls a
//     runtime environment runs under the lease of that environment (BEP-1087); it is added
//     with the runtime Machines.
//   - Listener.Listen returns a channel of Notification on a direct connection apart from
//     the pool. After it connects again it sends a Notification with Reconnected set.
//
// The loop applies one Step to a target at a time:
//
//  1. Current. When there is no row or Desired is empty, the handling ends.
//  2. When a Step matches the row (State is From and Desired is Desired), Apply it once.
//     Otherwise the handling ends.
//  3. On Done, the scan is woken so the next Step runs without waiting for the poll. On
//     Stale it is not, since the writer that moved the row notifies. On Retry, the failure
//     is recorded. When no Step matches, a warning is logged.
//
// The loop: `NewWorker(cfg, deps)` returns a Worker, `Register(w, m, opts)` adds a Machine
// before Run, and the Worker is a routine.Routine that every server runs.
//
//   - Every server checks the lease `global` at once and a third of the TTL after each
//     check: TryAcquire when it does not hold it, Renew when it does. The Machines run
//     only on the server that holds it.
//   - TryAcquire false: another server holds it; the next check tries again. Renew false:
//     the lease is lost; the Machines stop and the lease is not released. A Renew error
//     keeps the lease until it expires, the TTL after the last successful TryAcquire or
//     Renew was sent; Renew runs with that time as its deadline. TryAcquire and Release
//     wait at most a third of the TTL.
//   - A panic of the code of a Machine and of RecordFailure is recovered where it is called.
//     When a routine of the Machines returns or panics otherwise, the next check starts the
//     Machines again under the same lease. A panic in a check is logged and the next check runs.
//     The Worker returns only when its context ends; then the Machines stop and the lease
//     is released.
//   - Each Machine has a scan routine and Options.Workers work routines. The scan finds the
//     candidates once the first Listen returned, then after a wake-up (a notification of
//     its type, a Reconnected notification or a handling) or Options.PollInterval, and a
//     further Options.ScanGap; wake-ups that arrive while it waits merge. A target is never handled
//     by two routines at once; a target the scan finds while it is handled wakes the scan
//     again after the handling.
//   - When Listen fails or its channel closes, the dispatcher listens again after
//     Config.ListenRetry and wakes every scan. Listen returns once it connects or fails.
//   - The next attempt time after a failure is `updated_at + Base * 2^(attempts-1)`, at most
//     Max, of the last failure row. A target waits for the scan that follows that time.
//   - Register is called before Run, not at the same time. It returns an error when Run has
//     started, when the Options are out of range,
//     when the entity type is already registered or when two Steps have the same (From,
//     Desired). NewWorker returns an error for an empty holder, a lease TTL or a listen retry
//     that is not positive, or a missing Deps field.
//   - Time comes from Deps.Clock (SystemClock in production).
package reconcile
