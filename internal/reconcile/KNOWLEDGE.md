---
name: reconcile-contract
type: reference
description: "The contract of the worker's reconcile layer: Reconciler, Machine, Action and the interfaces of the lease, the wake-up and the retry record, the four steps of Reconcile, how an entity attaches"
scope: internal/reconcile
keywords: [reconcile, Reconciler, Machine, Action, Transition, lease, term, RetryStore, Listener, Stale, Retry]
sources:
  - internal/reconcile/doc.go
generated:
  by: claude-code/sonnet-5.5
  at: 2026-12-13
status: draft
---

# The contract of the reconcile layer

The worker's loop calls only the interfaces of this package and knows neither the store nor the runtime implementation. Only three things differ per entity: the transition table (`domain/worker.Transition`), the `Machine` of the store and the `Action` that starts external work.

## For now only the contract exists; the implementations in the table below do not exist yet

| Interface | Implemented in |
|---|---|
| `LeaseStore`, `RetryStore` | `store/postgres/reconcile/lease`, `store/postgres/reconcile/retry` |
| `Listener` | The direct LISTEN connection in `store/postgres/reconcile` |
| The loop (`NewWorker`), the `Reconciler` of a `Machine` (`New`) | `reconcile` |
| `Machine` | `store/postgres/reconcile/<entity>` |

- `internal/reconcile` holds interfaces and types only: no loop, no store, no `New` and no `NewWorker`.
- `reconcile` imports only `domain` and the standard library. `depguard` rejects a store, a runtime implementation, the DB driver and `database/sql`.
- `reconcile/<entity>` packages do not import each other (`siblingimport`).

## A Reconciler returns Done, Stale or Retry

- `Done` means the work is finished. `Stale` means the conditional update changed no row, and the loop handles it as a success. On `Retry` the loop records the `Failure` in `RetryStore` and tries again at a longer interval. It never gives up.
- An `error` that `Reconcile` returns is an unexpected failure. The loop records it as a failure with no code and tries again.
- `Candidates` returns at most limit rows and leaves out a row whose next attempt time has not come.

## The lease, the wake-up and the retry record are bound by the lease term

| Item | Rule |
|---|---|
| lease | One global lease, `global`. A lease per execution environment is not part of this contract |
| `Renew` | Extends the lease only while the term is unchanged. `false` means the lease is lost, and the loop stops the reconcilers of that lease |
| Recording | A write that records state carries the lease term as a condition. A write of a worker that lost the lease changes no row |
| `RecordFailure` | Increases the attempt count, sets the next attempt time and writes the failure history row in one transaction, on the condition of the lease term |
| `Clear` | Removes the record of a target that succeeded. The lease term is the condition, and when the term has changed it removes nothing |
| `Listen` | Receives notifications on a direct connection apart from the pool and sends a `Reconnected` notification after it connects again. That notification has an empty `Type`, and the loop checks every candidate |

## A Reconciler with a Machine handles one target in four steps

An entity declares a transition table and implements `Machine` in its store. `New` makes the `Reconciler` of a `Machine`. For one target, `Reconcile` does the following.

1. Reads `Current`. When there is no row or `Desired` is empty, the result is `Done`.
2. When a transition matches (the state is `From` and the desired_state is `Desired`), it runs `Apply`. On `Done` it goes back to step 1, at most as many times as there are transitions. `Stale` and `Retry` are returned as they are.
3. When no transition matches and the state has an `Action`, it returns the result of `Start`.
4. Otherwise the result is `Done`.

| Role | Held by |
|---|---|
| Declares the transition table | The entity (for example `domain/lifecycle.Transitions`) |
| `Apply` | The `Machine` of the store. It checks the condition, runs the effect, the update (or the delete) on `state = From` and the lease term, and writes the history, in one transaction |
| Finding candidates, continuing | The loop and the steps of `Reconcile` |
| Starting external work | `Action`. It only starts the work and does not wait for it to finish |

- A transition with `Transition.Removes` deletes the row, and the `to_state` of its history row is `Desired`. `To` is not used then.
- `New` returns an error when two transitions have the same `(From, Desired)` or when two `Action`s have the same state.
- `lifecycle.Transitions` declares `begin_purge` (`deleted`, `purged` → `purging`) and `purge` (`purging`, `purged` → the row is deleted).

## Attached entities

None yet. When an entity attaches, list it in a table in this section.
