---
name: reconcile-contract
type: reference
description: "The contract of the worker's reconcile layer: Reconciler, Machine, Action and the interfaces of the lease, the wake-up and the retry record, the four steps of Reconcile, how an entity attaches"
scope: internal/reconcile
keywords: [reconcile, Reconciler, Machine, Action, Transition, lease, term, RetryStore, Listener, Stale, Retry]
sources:
  - internal/reconcile/doc.go
  - internal/reconcile/reconcile.go
generated:
  by: claude-code/sonnet-5.5
  at: 2026-12-13
updated:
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

See the package documentation in `internal/reconcile/doc.go` (Contract: the results and the failure).

## The lease, the wake-up and the retry record are bound by the lease term

See the package documentation in `internal/reconcile/doc.go` (Contract: the lease, its scope and its release, `RetryStore` and `Listener`).

## A Reconciler with a Machine handles one target in four steps

See the package documentation in `internal/reconcile/doc.go` (Machine and Action: the four steps, the retry time and the rules, including the check of a transition out of a state with an Action).

## Attached entities

None yet. When an entity attaches, list it in a table in this section.
