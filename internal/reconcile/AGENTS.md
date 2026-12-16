# reconcile: Guardrails

The contract of the worker's reconcile layer is in `doc.go`; the background is in `KNOWLEDGE.md`. The layer and import rules are in `internal/AGENTS.md`.

## Attach an entity

In this order:

1. The transition table: `lifecycle.Transitions` for the deletion lifecycle, or a table the entity declares with `worker.Transition`.
2. The store of the Machine, `store/worker/<entity>`: the candidate query, the batch read of the current state and one operation per transition. An operation runs the lock of the rows of a batch, the precondition, the effect and the records of the successes and of the failures it was given (one `history.Writer.Record`) in one transaction, and returns the facts. It does not decide.
3. The Machine, `worker/machines/<entity>`: defines the store operations it needs as its own interface and provides `Current` and `Steps`.
4. A Step, `worker/machines/<entity>/<step>.go` (package `<entity>machine`): one file per transition. It declares the transition, looks up its candidates (`Candidates`), passes the failure content of each fact to the store operation and decides the result of each row (`Done`, `Stale`, `Retry`, `Wait`) from the facts it returns.
   Steps of one `(From, Desired)` differ in `Phase` and are in priority order. The store operation of a Step checks again, in its transaction, `state = From`, the condition of the transition and that the row does not meet the condition of an earlier Step (`Stale` otherwise); its `Candidates` leaves out the rows of the earlier conditions and the targets within the Backoff of the last failure row of its phase after the last state change. An external operation a state starts is an `Action` (`ActionMachine`), not a Step; its `Candidates` takes `skip`, the targets it asked for within `Options.PollInterval`, and leaves them out before the limit; registering an operation row goes through `store/common/runtimeobject`. A Step that moved with a failure result writes a `history.StateChange` with `Result` failure. A write that must wake another entity type calls `wakeup.Notifier.Notify` in the store operation after the commit.
5. The registration with `reconcile.Register` in the slot of the table, `worker/app/machine_<entity>.go` (`machineSlots` in `machines.go` lists the slots and does not change): `built` returns true and `register` registers the Machine. `TestEveryTableWithALifecycleHasARegisteredMachine` (`worker/app`, with a database) fails for a table with `state` and `desired_state` that has no slot, and for a built slot whose Machine is not registered.

A job with no Machine (a periodic job) is registered with `Worker.RegisterRoutine(name, routine)` where `worker/app` builds the Worker; it runs on the server that holds the lease `name`.

| Job | Lease | Package | Store |
|---|---|---|---|
| Retention sweep | `retention` | `worker/retention` (`retentionjob`) | `store/worker/retention` |
| Notification sender | `notification` | `worker/notification` (`notificationjob`) | `store/worker/notification` |

A job package defines the interface of its store (and of its sender) and implements `Name` and `Run` without importing `internal/routine`. `worker/app/jobs.go` registers the jobs, and the options of a job are fields of `worker/app` `Options`.

## Change the contract

- When you change the contract in `doc.go`, change the contract section of `KNOWLEDGE.ko.md` and `KNOWLEDGE.md` in the same change. `go run ./tools/doclint check --base origin/v2` (pre-push and CI) and `--staged` (pre-commit) fail when a source of a `KNOWLEDGE.md` changes without it.
