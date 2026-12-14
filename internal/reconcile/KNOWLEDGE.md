---
name: reconcile-contract
type: reference
description: "The structure and contract of the worker's reconcile layer: the Reconciler, its triggers (lease, listen), the Machine and Step of an entity, the store of a Machine, failure records, one Step per handling, how an entity attaches"
scope: internal/reconcile
keywords: [reconcile, Reconciler, Machine, Step, Transition, lease, FailureStore, Notification, Stale, Retry, scan, worker/machines]
sources:
  - internal/reconcile/doc.go
  - internal/reconcile/reconcile.go
  - internal/reconcile/worker.go
  - internal/reconcile/session.go
  - internal/reconcile/machine.go
  - internal/reconcile/lease_claim.go
  - internal/reconcile/leased_routine.go
generated:
  by: claude-code/sonnet-5.5
  at: 2026-12-13
updated:
  by: claude-code/opus-5.5
  at: 2026-12-14
status: draft
---

# The structure and contract of the reconcile layer

The worker's Reconciler runs on a lease and on notifications, and runs the Machine registered for each entity. The Reconciler does not know a store, a runtime implementation or an entity.

The contract is in `doc.go` and `reconcile.go`. BAI-2199 adds the implementations of the triggers and the failure record, and BAI-2201 the Machine and the store of domain.

## The structure is the Reconciler, triggers, a Machine and its Steps, the store of a Machine, and failure records

| Part | Does | Package |
|---|---|---|
| Reconciler | Runs the registered Machines only on the server that holds the lease. On a notification or a period it finds the candidates and applies one Step to each target, and decides the next attempt from the result | `reconcile` |
| trigger | `LeaseStore`: decides which worker runs. The notification channel (`Deps.Notifications`): tells when to wake up | The lease contract in `reconcile`, its implementation in `store/worker/lease`. A routine of `store/worker/listen` sends the notifications, and the worker app starts it |
| Machine | Groups the candidate query, the current state read and the list of transitions (`Step`) of one entity | `worker/machines/<entity>` |
| Step | Takes one transition of the transition table (`Transition()`). Runs a store operation and decides `Done`, `Stale` or `Retry` and the failure content from the returned fact | One file per Step in `worker/machines/<entity>` |
| Store of a Machine | The candidate query, the current state read and one operation per transition of the entity. An operation runs the row lock, the precondition, the effect and the transition record in one transaction, and returns a fact without deciding | `store/worker/<entity>` |
| Failure record | Records `Retry` and an error or a panic of a Step as a failure row of the transition record | Contract `FailureStore` in `reconcile`, implementation in `store/worker/history` (package `workerhistory`) |

- The assembly (`worker/app`) puts the trigger and `FailureStore` implementations into the Reconciler, builds a Machine with its store for each entity and registers it with `reconcile.Register`.
- A Machine and its Steps do not know the triggers or the lease.
- The fact types a store operation returns are in `domain` (`domain/lifecycle` for the deletion lifecycle), so a store does not import a Machine package.
- `reconcile` imports only `domain/entity`, `domain/worker`, the standard library and `routine`. `depguard` rejects the other `internal` packages, the DB driver and `database/sql`.
- `worker/machines/<entity>` (package name `<entity>machine`) imports only `reconcile` and `domain`. It defines the store operations it needs as an interface of its own package, and `store/worker/<entity>` implements it.
- `worker/machines/<entity>` packages do not import each other, nor do `store/worker/<entity>` packages (`siblingimport`). `lease`, `listen` and `history` in `store/worker` are shared packages, not entities.

| Value | Package |
|---|---|
| Values the Reconciler and the stores exchange: `Lease` (name, holder, term), `Notification`, `Failure`, `FailureRecord` | `domain/worker`. A store does not import `reconcile` |
| Facts a store operation returns: changed / changed first by another writer / children remain, and so on | `domain/lifecycle`, `domain/<entity>` |
| Values an entity declares: `Row`, `Transition` | `domain/worker`. `domain/lifecycle` declares the transition table with these types. `RetryRecord` is removed |

## A Step returns Done, Stale or Retry

- `Done` means one transition finished.
- `Stale` means the store operation could not lock the row with `state = From`. Another writer changed it first, and the Reconciler treats it as a success.
- `Retry` means the transition cannot run yet. The Step returns the failure content (phase, code, message) with it.
- An `error`, a panic or an unknown result of a Step is an unexpected failure. The Reconciler handles it as a `Retry` with no code.
- The Reconciler puts the tried transition into the failure content of `Retry`, records it through `FailureStore` in a separate transaction and tries again. `from_state` of the failure row is the state when it was tried (not necessarily the current state), and `to_state` is the next state of that transition (`Desired` for a transition that deletes the row). The record does not change the state and has no condition.
- An error or a panic of `Candidates` or `Current` of a Machine is not recorded as a failure row; it is only logged. The next scan tries again.
- A repeated failure raises `attempts` of the last failure row and updates its `updated_at`. There is no separate retry table.
- The interval of the next attempt is set by `Options.Backoff` of the Reconciler (`Base`, `Max`). The Reconciler passes them to `Candidates`, and the store leaves out a target whose time computed from `updated_at` and `attempts` has not come, only when `from_state` of the last failure row equals the current state. An old failure row from before a state change is not used for the interval.
- `Candidates` returns at most limit of the remaining targets.

## The lease decides the server that runs, and conditional writes keep the writes correct

| Item | Rule |
|---|---|
| lease | A Machine that uses only the DB runs under the lease `global`. A Machine that calls an execution environment runs under the lease of that environment (BEP-1087). Leases per environment are added with the runtime Machines |
| Run | Every server checks the lease: once at the start, then a third of the TTL after each check ends. It runs `TryAcquire` when it does not hold the lease and `Renew` when it does. Only the server that holds the lease runs the Machines, and the Machines do not receive the lease |
| `TryAcquire` | `false` means another server holds it; the next check tries again. Its deadline is a third of the TTL |
| `Renew` | Extends only while the term is unchanged. `false` means the lease was lost, and the Machines stop. An error keeps the lease until it expires. It expires the TTL after the last successful `TryAcquire` or `Renew` was sent. `Renew` is sent with that time as its deadline, and an expired lease is dropped without a `Renew` |
| `Release` | Does not delete the row; expires it with `expires_at = now()` only when the holder and the term match. Rows of `leases` are never deleted, so the term only grows. It is called when the server stops, after the Machines stop, with a third of the TTL as its deadline. A lost lease is not released |
| Correctness | The lease keeps servers from doing the same work at the same time. It does not keep the writes correct: the Machines of a server that lost the lease can run until they stop after the expiry, and their writes can commit late. A store operation locks the row with `state = From` and checks the conditions, so it applies a transition once. A late failure row does not delay a target, since the Backoff uses only a last failure row whose `from_state` is the current state. There is no term check (fencing). Only `store/worker/lease` reads and writes the `leases` table |
| Restart | A panic of the code of a Machine (`Candidates`, `Current`, `Steps`, `Apply`) and of `RecordFailure` is recovered where it is called. When a routine of the Machines returns or panics otherwise, it is cleaned up at once and the next check starts it again under the same lease. A panic in a check is logged and the next check follows. It does not end before the server stops |
| Notifications | A routine of `store/worker/listen` receives the notifications on a direct connection separate from the pool and sends them on the `Deps.Notifications` channel. The worker app starts it in its own group, and it always runs, whether or not this server holds the lease. Each time it starts to listen, the first time included, it sends a `Connected` notification, and the Reconciler wakes the scan of every Machine, since the notifications sent while it did not listen are lost. When the channel closes, the Reconciler scans only on the poll |

## The Reconciler applies one Step to a target at a time

1. Read `Current`. When there is no row or `Desired` is empty, the handling ends.
2. When a Step matches (the state is `From` and the desired state is `Desired`), run its `Apply` once. Otherwise the handling ends.
3. On `Done`, wake the scan so the next Step runs without waiting for the poll. On `Stale`, do not wake it, since the writer that moved the row notifies. On `Retry`, record the failure and try again after the Backoff. When no Step matches, log a warning.

- Each Machine has one scan routine and `Options.Workers` work routines. The scan finds the candidates at the start, then after a wake-up (a notification of its type, a `Connected` notification or a handling) or `Options.PollInterval`, and a further `Options.ScanGap`. Wake-ups that arrive while it waits merge into one.
- Two work routines never handle one target at the same time. When the scan finds a target while it is handled, the scan is woken again after the handling.

| Role | Owner |
|---|---|
| Declare the transition table | The entity (for example `domain/lifecycle.Transitions`) |
| Choose the Step, record failures | Reconciler |
| Decide the result and the failure content | Step (`worker/machines/<entity>`) |
| Lock of the row with `state = From`, precondition (such as checking child rows), effect (update or delete), record of a successful transition | Store of the Machine (`store/worker/<entity>`), in one transaction |

- The precondition check and the effect are in the same transaction. A separate read followed by another transaction lets a child row appear in between.
- A transition with `Transition.Removes` deletes the row, and `to_state` of its transition record is `Desired`. `To` is not used then.
- `NewWorker` returns an error when a field of `Deps` is missing. `Register` is called before `Run`, not at the same time. It returns an error after `Run` started, when the `Options` are out of range, when two Steps have the same `(From, Desired)`, or when the same entity type is registered twice.
- `lifecycle.Transitions` declares `begin_purge` (`deleted`, `purged` → `purging`) and `purge` (`purging`, `purged` → the row is deleted).

## Attached entities

| Entity | Machine | Store | Transition table |
|---|---|---|---|
| domain | `worker/machines/domain` (Steps: `begin_purge`, `purge`) | `store/worker/domain` (`BeginPurge`, `Purge`) | `lifecycle.Transitions`. When `Purge` returns that child projects or users remain, the `purge` Step returns `Retry` |
