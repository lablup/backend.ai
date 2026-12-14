---
name: reconcile-contract
type: reference
description: "The structure and contract of the worker's reconcile layer: the Reconciler, its triggers (lease, listen), the Machine and Step of an entity, the store of a Machine, failure records, the four steps of Reconcile, how an entity attaches"
scope: internal/reconcile
keywords: [reconcile, Reconciler, Machine, Step, Action, Transition, lease, term, CheckTerm, FailureStore, Listener, Stale, Retry, worker/machines]
sources:
  - internal/reconcile/doc.go
  - internal/reconcile/reconcile.go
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

This document is the structure that BAI-2199, BAI-2200 and BAI-2201 implement. Until those changes, `doc.go` and `reconcile.go` are the previous contract (`RetryStore`, `Machine.Apply` in the store), and BAI-2200 changes `doc.go` to this contract. The depguard and `siblingimport` rules below that the current configuration lacks are added by BAI-2199 and BAI-2200.

## The structure is the Reconciler, triggers, a Machine and its Steps, the store of a Machine, and failure records

| Part | Does | Package |
|---|---|---|
| Reconciler | While it holds the lease, wakes up on a notification or a period and runs the registered Machines. Decides the next attempt from the result | `reconcile` |
| trigger | `LeaseStore`: decides which worker runs. `Listener`: tells when to wake up | Contract in `reconcile`, implementations in `store/worker/lease` and `store/worker/listen` |
| Machine | Groups the candidate query, the current state read and the list of transitions (`Step`) of one entity | `worker/machines/<entity>` |
| Step | Takes one transition of the transition table (`Transition()`). Runs a store operation and decides `Done`, `Stale` or `Retry` and the failure content from the returned fact | One file per Step in `worker/machines/<entity>` |
| Store of a Machine | The candidate query, the current state read and one operation per transition of the entity. An operation runs the term check, the row lock, the precondition, the effect and the transition record in one transaction, and returns a fact without deciding | `store/worker/<entity>` |
| Failure record | Records `Retry` and an error of `Reconcile` as a failure row of the transition record | Contract `FailureStore` in `reconcile`, implementation in `store/worker/history` (package `workerhistory`) |

- The assembly (`worker/app`) puts the trigger and `FailureStore` implementations into the Reconciler, builds a Machine with its store for each entity and registers it with `reconcile.Register`.
- A Machine and its Steps do not know the triggers. A Step only passes the `Lease` (name, term) it receives to the store operation.
- The fact types a store operation returns are in `domain` (`domain/lifecycle` for the deletion lifecycle), so a store does not import a Machine package.
- `reconcile` imports only `domain/entity`, `domain/worker`, the standard library and `routine`. `depguard` rejects a store, a runtime implementation, the DB driver and `database/sql`.
- `worker/machines/<entity>` (package name `<entity>machine`) imports only `reconcile` and `domain`. It defines the store operations it needs as an interface of its own package, and `store/worker/<entity>` implements it.
- `worker/machines/<entity>` packages do not import each other, nor do `store/worker/<entity>` packages (`siblingimport`). `lease`, `listen` and `history` in `store/worker` are shared packages, not entities, and an entity store may import `lease` and `history`.

| Value | Package |
|---|---|
| Values the Reconciler and the stores exchange: `Lease` (name, term), `Notification`, `Failure` | `domain/worker`. A store does not import `reconcile` |
| Facts a store operation returns: changed / changed first by another writer / children remain, and so on | `domain/lifecycle`, `domain/<entity>` |
| Values an entity declares: `Row`, `Transition` | `domain/worker`. `domain/lifecycle` declares the transition table with these types. `RetryRecord` is removed |

## A Step returns Done, Stale or Retry

- `Done` means one transition finished.
- `Stale` means the store operation could not lock the row with `state = From` or the lease term check failed. Another writer changed it first or the lease was lost, and the Reconciler treats it as a success. When the lease was lost, the Reconciler stops the Machines of that lease at the next `Renew`.
- `Retry` means the transition cannot run yet. The Step returns the failure content (phase, code, message) with it.
- An `error` returned by `Reconcile` is an unexpected failure.
- The Reconciler records `Retry` and an error through `FailureStore` in a separate transaction and tries again. It records the failure also when it starts an `Action` after `Retry`. The record does not change the state, and its condition is the lease term. The failure row keeps the state at that time (`from_state`).
- A repeated failure raises `attempts` of the last failure row and updates its `updated_at`. There is no separate retry table.
- The interval of the next attempt is set by the `Options` of the Reconciler (`BackoffBase`, `BackoffMax`). The Reconciler passes them to `Candidates`, and the store leaves out a target whose time computed from `updated_at` and `attempts` has not come, only when `from_state` of the last failure row equals the current state. An old failure row from before a state change is not used for the interval.
- `Candidates` returns at most limit of the remaining targets.

## The lease and the wake-up are tied by the lease term

| Item | Rule |
|---|---|
| lease | A Machine that uses only the DB runs under the lease `global`. A Machine that calls an execution environment runs under the lease of that environment (BEP-1087). Leases per environment are added with the runtime Machines |
| `Release` | Does not delete the row; expires it with `expires_at = now()` only when the holder and the term match. Rows of `leases` are never deleted, so the term only grows |
| `Renew` | Extends only while the term is unchanged. `false` means the lease was lost, and the Reconciler stops the Machines of that lease |
| Fencing | The store of a Machine and `FailureStore` call `lease.CheckTerm(tx, Lease)` first in the write transaction. It locks the `leases` row with the same name and term `FOR SHARE` until the commit, so no other worker can take the lease in between. Without the row it is false, and the operation writes nothing and returns the fact that corresponds to `Stale`. Only `store/worker/lease` reads and writes the `leases` table |
| `Listen` | Receives notifications on a direct connection separate from the pool, and sends a `Reconnected` notification after reconnecting. That notification has an empty `Type`, and the Reconciler checks all candidates |

## The Reconciler handles a target in four steps

1. Read `Current`. When there is no row or `Desired` is empty, the result is `Done`.
2. When a Step matches (the state is `From` and the desired state is `Desired`), run its `Apply`. On `Done`, start again from 1, at most as many times as there are transitions. Return `Stale`. On `Retry`, go to 3 when the current state has an `Action`, otherwise return `Retry`.
3. When the current state has an `Action`, return the result of `Start`.
4. Otherwise the result is `Done`.

| Role | Owner |
|---|---|
| Declare the transition table | The entity (for example `domain/lifecycle.Transitions`) |
| Choose the Step, repeat, record failures | Reconciler |
| Decide the result and the failure content | Step (`worker/machines/<entity>`) |
| Term check, lock of the row with `state = From`, precondition (such as checking child rows), effect (update or delete), record of a successful transition | Store of the Machine (`store/worker/<entity>`), in one transaction |
| Start external work | `Action`. It only starts the work and does not wait for it to finish |

- The precondition check and the effect are in the same transaction. A separate read followed by another transaction lets a child row appear in between.
- A transition that leaves a state with an `Action` checks in its transaction whether the work of that `Action` finished. When it has not, the result is `Retry`.
- `Start` runs again on every check, so the external work must be idempotent.
- A transition with `Transition.Removes` deletes the row, and `to_state` of its transition record is `Desired`. `To` is not used then.
- `Register` returns an error when two Steps have the same `(From, Desired)`, when two `Action`s have the same state, or when the same entity type is registered twice.
- `lifecycle.Transitions` declares `begin_purge` (`deleted`, `purged` → `purging`) and `purge` (`purging`, `purged` → the row is deleted).

## Attached entities

| Entity | Machine | Store | Transition table |
|---|---|---|---|
| domain | `worker/machines/domain` (Steps: `begin_purge`, `purge`) | `store/worker/domain` (`BeginPurge`, `Purge`) | `lifecycle.Transitions`. When `Purge` returns that child projects or users remain, the `purge` Step returns `Retry` |
