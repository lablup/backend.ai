# reconcile: Guardrails

The contract of the worker's reconcile layer is in `doc.go`; the background is in `KNOWLEDGE.md`. The layer and import rules are in `internal/AGENTS.md`.

> Layer figures: [entry](../../docs/architecture/code/entry.svg).

## Layer rules

| Package | Does | Does not | Defines |
|---|---|---|---|
| `reconcile` | the worker's Reconciler | import a store, a runtime implementation, an entity package, the DB driver or `database/sql` | the interfaces of the triggers, the Machine and the failure record |

- The contract is in `doc.go`: `Machine`, `Step`, `Action`, `LeaseStore`, `FailureStore`.

## Attach an entity

In this order:

1. The transition table: `lifecycle.Transitions` for the deletion lifecycle, or a table the entity declares with `worker.Transition`.
2. The store of the Machine, `store/worker/<entity>`: the candidate query, the batch read of the current state and one operation per transition.
   - In one transaction an operation runs the lock of the rows of a batch, the precondition, the effect and the records of the successes and of the failures it was given (one `history.Writer.Record`).
   - It returns the facts. It does not decide.
3. The Machine, `worker/machines/<entity>`: defines the store operations it needs as its own interface and provides `Current` and `Steps`.
4. A Step, `worker/machines/<entity>/<step>.go` (package `<entity>machine`): one file per transition.
   - It declares the transition, looks up its candidates (`Candidates`), passes the failure content of each fact to the store operation and decides the result of each row (`Done`, `Stale`, `Retry`, `Wait`) from the facts it returns.
   - Steps of one `(From, Desired)` differ in `Phase` and are in priority order.
   - The store operation of a Step checks again, in its transaction, `state = From`, the condition of the transition and that the row does not meet the condition of an earlier Step (`Stale` otherwise).
   - Its `Candidates` leaves out the rows of the earlier conditions and the targets within the Backoff of the last failure row of its phase after the last state change.
   - An external operation a state starts is an `Action` (`ActionMachine`), not a Step. Its `Candidates` takes `skip`, the targets it asked for within `Options.PollInterval`, and leaves them out before the limit.
   - Register an operation row through `store/common/runtimeobject`.
   - A Step that moved with a failure result writes a `history.StateChange` with `Result` failure.
   - A write that must wake another entity type calls `wakeup.Notifier.Notify` in the store operation after the commit.
5. The registration with `reconcile.Register` in the slot of the table, `worker/app/machine_<entity>.go`: `built` returns true and `register` registers the Machine.
   - `machineSlots` in `machines.go` lists the slots and does not change.
   - `TestEveryTableWithALifecycleHasARegisteredMachine` (`worker/app`, with a database) fails for a table with `state` and `desired_state` that has no slot, and for a built slot whose Machine is not registered.

A job with no Machine is registered on the Worker that `worker/app` builds:

| Job | Register with | Lease |
|---|---|---|
| A periodic job | `Worker.RegisterRoutine(name, routine)` | `name` |
| A periodic job of an entity type with a Machine | `Worker.RegisterTypeRoutine(type, routine)`, after `reconcile.Register` | that of the type |
| One lease for each row of a table, with names not known at the build | `Worker.RegisterLeasedSet` | one per name |

A `Job` of `RegisterLeasedSet` receives the acquired `worker.Lease`; a write conditions itself on its `Term`.

## Change the contract

- When you change the contract in `doc.go`, change the contract section of `KNOWLEDGE.ko.md` and `KNOWLEDGE.md` in the same change. `go run ./tools/doclint check --base origin/v2` (pre-push and CI) and `--staged` (pre-commit) fail when a source of a `KNOWLEDGE.md` changes without it.
