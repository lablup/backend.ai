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
  - internal/domain/lifecycle
  - internal/reconcile/session.go
  - internal/reconcile/machine.go
  - internal/reconcile/lease_claim.go
  - internal/reconcile/leased_routine.go
  - internal/store/common/runtimeobject/runtimeobject.go
generated:
  by: claude-code/sonnet-5.5
  at: 2026-12-13
updated:
  by: claude-code/sonnet-5.6
  at: 2026-12-28
status: draft
---

# The structure and contract of the reconcile layer

> Layer figures: [entry](../../docs/architecture/code/entry.svg)

The worker's Reconciler runs on a lease and on notifications, and runs the Machine registered for each entity. The Reconciler does not know a store, a runtime implementation or an entity.

The contract is in `doc.go` and `reconcile.go`. BAI-2199 adds the implementations of the triggers and the failure record, and BAI-2201 the Machine and the store of domain.

## The structure is the Reconciler, triggers, a Machine and its Steps, the store of a Machine, and failure records

| Part | Does | Package |
|---|---|---|
| Reconciler | Runs the registered Machine of each entity type only on the server that holds the lease of the type. For each Step, on a notification or a period, it finds the candidates, applies them in batches and decides the wake-ups from the results | `reconcile` |
| trigger | `LeaseStore`: decides which worker runs. The notification channel (`Deps.Notifications`): tells when to wake up | The lease contract in `reconcile`, its implementation in `store/worker/lease`. A routine of `store/worker/listen` sends the notifications, and the worker app starts it |
| Machine | Groups the current state read and the list of transitions (`Step`) of one entity. A Step looks up and applies the candidates of its transition | `worker/machines/<entity>` |
| Step | Takes one transition of the transition table (`Transition()`). Runs one store operation for the rows of that transition and decides `Done`, `Stale`, `Retry` or `Wait` for each row from the returned facts. It decides the failure content of each fact and passes it to the store operation | One file per Step in `worker/machines/<entity>` |
| Store of a Machine | The candidate query, the batch read of the current state and one operation per transition of the entity. An operation runs the lock of the rows of a batch, the precondition, the effect and the transition records of the successes and the failures in one transaction, and returns the facts without deciding | `store/worker/<entity>` |
| Failure record | Records the rows of a Step that did not commit (an error, a panic) as failure rows of the transition record at once | Contract `FailureStore` in `reconcile`, implementation in `store/worker/history` (package `workerhistory`) |

- The assembly (`worker/app`) puts the trigger and `FailureStore` implementations into the Reconciler, builds a Machine with its store for each entity and registers it with `reconcile.Register`. A database test of `worker/app` checks that every table with `state` and `desired_state` has a registered Machine.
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

## A Step returns Done, Stale, Retry or Wait, and an Action returns Done, Applied, Stale, Retry or Wait

- `Done` means one transition finished.
- `Stale` means the store operation found no row with `state = From` that meets the condition of the transition and no condition of an earlier Step of the same `(From, Desired)`: another writer changed it first, or it came to meet an earlier condition after the lookup. The Reconciler treats it as a success.
- `Retry` means the transition cannot run yet. The store operation already wrote the failure row of the row in the transaction of the transition. The failure content (phase, code, message) is what the Step decided for each fact and passed to the store operation.
- `Wait` means the transition waits for other work, such as the children of the target. The store operation wrote nothing, and the target is tried again on the next wake-up or poll, with no Backoff. So that waiting targets do not fill the limit of the lookup, `Candidates` of a Step that can return `Wait` leaves out a target whose wait condition still holds. `Wait` is for a condition that changed between the lookup and the apply.
- An `error` or a panic of a Step is a failure in which the store operation did not commit. With two or more rows, the Reconciler splits the batch in halves and applies them again, so that one row that keeps failing does not keep the other rows from moving. When a single row still fails, it records a failure with no code for that row through `FailureStore`, in a separate transaction.
- A result count other than the rows or an unknown result is a bug of the Step, and the store operation may have committed. The Reconciler records a failure with no code for each row of that batch.
- `from_state` and `to_state` of a failure row of an attempt that did not move are the state when it was tried (not necessarily the current state), and its `phase` is the stage. A failure record does not change the state. A transition that moved with a failure result is a state change row of the store operation, not a failure row.
- An error or a panic of `Candidates` of a Step or `Current` of a Machine is not recorded as a failure row; it is only logged. The next scan tries again.
- A repeated failure raises `attempts` of the last failure row of its phase after the last state change of the target and updates its `updated_at`. There is no separate retry table.
- The interval of the next attempt is set by `Options.Backoff` of the Reconciler (`Base`, `Max`). The Reconciler passes them to `Candidates` of a Step, and the store leaves out a target whose time computed from `updated_at` and `attempts` has not come, from the last failure row of the phase of the Step after the last state change of the target. A failure row of another phase, or one from before a state change, is not used for the interval.
- `Candidates` returns at most limit of the remaining targets in `From` of the Step with its `Desired` that meet its condition.

## Several Steps of one state, Actions and routines

| Part | Rule |
|---|---|
| Step identity | `(From, Desired, Phase)`. Steps with the same `(From, Desired)` and another `Phase` register, each with its own condition and retry interval. The same three values are a `Register` error. The same `Phase` with another `Desired` registers: one failure row key serves both, since a row has one `Desired` |
| Priority and condition | The order of `Machine.Steps()` is the priority of the Steps of one `(From, Desired)`. The condition is decided again in the store operation of the transition, in one transaction: `state = From`, the condition of the transition and that the row does not meet the condition of an earlier Step (BEP-1087, "Transition"). A row that fails a check is `Stale`. The operation locks the row first and reads the condition in separate statements after the lock; one statement that locks and reads the other tables would read them as of before the wait for the lock. The reconcile layer does not decide it outside the transaction. `Candidates` leaves out the rows an earlier Step's condition matches too, so a later Step does not run while an earlier one waits for its retry |
| Retry interval | The Backoff of a Step reads the last failure row of its `Phase` after the last state change of the target (a row whose `from_state` and `to_state` differ, a creation included): a row with `from_state` and `to_state` equal to the state and `result` failure. The history merges a failure into that row (BEP-1095, "Merge"), so two Steps that fail in turn each raise `attempts` of their own row, and one failure does not delay the other Step |
| Action | `Action` starts an external operation, or changes values a Step or an Action reads, in a state and changes no state: `Phase()`, `State()`, `Candidates`, `Apply`. A Machine with Actions also implements `ActionMachine` (`Actions()`). It runs in its state with any desired state and whether or not a Step has a transition from it, so `purging` can start a deletion while its Step waits. `(From, Desired, Phase)` is unique among Steps, so Steps of another `Desired` may share a phase. The phase of an Action differs from every phase of the Steps that leave its state and of the other Actions of that state; another state may reuse it |
| Action candidates | The targets with no registration row, with a registration and no first report, or with an observation the spec says to request again. `Candidates` takes the targets the Action returned `Done` or `Applied` for within `Options.PollInterval`, not touched since, as `skip` and leaves them out before it applies the limit (a filter after the lookup lets them fill it), and leaves out a target whose given-up error is stored as an observation. The Reconciler keeps `skip` in memory, as (phase, target id) with the time until which it holds, and forgets an entry at the scan after that time. A lease that is lost or a worker that restarts forgets it, and the target is asked once more; the request is idempotent. A failed request uses the Backoff of its phase. After it asks, the Action's scan runs once more for the targets beyond the limit |
| Action result | `Apply` registers the operation (`runtimeobject.Writer.Register`, in its transaction) and requests it after the commit. `Done`: only an external request, which wakes nothing. `Applied`: values in the DB that a Step or an Action of the type reads changed, which wakes the scans of the type with no row moved; an entity whose state stays but whose content is the condition of the next transition uses it. A Step cannot return `Applied` |
| Action failure | A failed request is a failure row with `from_state` and `to_state` the state of the Action (BEP-1095, "Row whose state stays") and the Action returns `Retry`. After a failure and a success the Action writes the completion row of its phase (a success row with `from_state` equal to `to_state`, `history.StateChange` with a `Phase`), so the next failure counts from 1; that row does not reset another phase. An Action that never failed writes no completion row unless its spec asks for a stage record. An error the Action gives up on is stored as an observation of the operation (its `runtime_objects` row: the observed state, and the error code and message of the observation; a model definition check is the observation of the storage work) and the Action returns `Applied`, so the Step that reads it runs at once (BEP-1087, "Trigger failure") |
| Failure that moved | A transition that moved with a failure result (a session that gives up and goes to `terminating`) is a `history.StateChange` with `Result` failure, `Phase`, `ErrorCode` and `Message`, written by the store operation of the Step; its `from_state` and `to_state` differ. A failure of an attempt that did not move has `from_state` equal to `to_state` and the stage in `phase` (`worker.Failure` has `State` only) |
| Wake another type | A write that makes the Machine of another entity type run commits first, then `wakeup.Notifier.Notify(type)` sends a NOTIFY in a transaction of its own. The store of the Machine takes the `*wakeup.Notifier` in its constructor, and the store operation calls it after the commit. `New` of `worker/app` builds the Notifier from the primary pool and gives it to `register` of a slot (`worker/app/machine_<entity>.go`) as `machineDeps.wake`; `wakeupSender` runs it in the worker group. The Step and the Machine do not see it. The worker already listens on the channel, so the type's scans wake. The same type wakes by `Done` and `Applied` |
| Machine of an entity with no request | A Machine of an entity with no request (replica group, replica) has an empty `Desired`, and its Steps use `lifecycle.NoRequest`. The force of the parent ends the children in the transaction of the parent, so such a Machine has no force Step |
| Wake a routine | `Worker.RegisterWake(t, waker)` makes a notification of the entity type `t`, and a `Connected` notification, call `waker.Wake()`, which returns at once also while the work does not run. A routine with no Machine uses it so it does not wait for its poll: the API server notifies `session_app_request` for the routine of the app requests. A notification of another type does not call it, and the poll finds the work of a lost one |
| Routine | `Worker.RegisterRoutine(name, job)` adds work with no Machine, such as a periodic job, under the lease `name`. It runs on one server that holds the lease, with the same acquire, renew, release and restart as a Machine. `name` differs from the other routine names and the entity types of the Machines. `Worker.Routines()` returns the names, as `Types()` returns the entity types |
| Type routine | `Worker.RegisterTypeRoutine(t, job)` adds work that runs under the lease of an entity type that has a Machine (the usage computation of the vfolder). It starts with the Machine when the lease is taken and ends with it when the lease is lost. Call it after `Register` and before `Run` |
| Leased set | `Worker.RegisterLeasedSet(LeasedSet)` adds work whose lease names are not known at build time, such as one lease per execution environment. Every `Interval` it calls `Names`, and for each name it holds the lease as a routine does and, while it holds it, runs the job `Job` builds from the acquired lease. The job knows the `term` and conditions its writes on it. A name `Names` no longer lists is stopped and its lease released |
| Owner purge | `lifecycle.OwnedTransitions()` is `Transitions()` and `begin_purge` (`ready`, `purged` → `purging`) for an entity that has an owner; the phase is the same as the one from `deleted`, since `From` differs. The API accepts a purge request only on a deleted entity, so a `ready` row with `purged` is a child whose owner is purged. The store of the entity writes `deleted_at` in the same update. An entity with a child in another state (a vfolder in `failed`) adds the transition of that state |

## The lease decides the server that runs, and conditional writes keep the writes correct

| Item | Rule |
|---|---|
| lease | A Machine that uses only the DB runs under the lease named by its entity type (`domain` and so on). Each type has its lease, so the types spread over the servers. A Machine that calls an execution environment runs under the lease of that environment (BEP-1087). The lease per environment and the limit of concurrent calls per environment are added by the work of the first Machine that calls a runtime, not by the reconcile contract |
| Distribution | A server waits `Config.AcquireDelay` for each lease it holds or is acquiring before it sends `TryAcquire`. When servers try at the same time, the server that holds fewer leases tends to acquire first. A held lease moves only when it expires or is released, so the leases do not spread over servers that start at different times until then |
| Run | Every server checks the lease: once at the start, then a third of the TTL after each check ends. It runs `TryAcquire` when it does not hold the lease and `Renew` when it does. Only the server that holds the lease of a type runs the Machine of the type, and the Machine does not receive the lease |
| `TryAcquire` | `false` means another server holds it; the next check tries again. Its deadline is a third of the TTL |
| `Renew` | Extends only while the term is unchanged. `false` means the lease was lost, and the Machines stop. An error keeps the lease until it expires. It expires the TTL after the last successful `TryAcquire` or `Renew` was sent. `Renew` is sent with that time as its deadline, and an expired lease is dropped without a `Renew` |
| `Release` | Does not delete the row; expires it with `expires_at = now()` only when the holder and the term match. The only rows of `leases` that are deleted are the expired leases of execution environments that no longer exist (`DeleteRemovedEnvironmentLeases`), so the term of a lease in use only grows. It is called when the server stops, after the Machines stop, with a third of the TTL as its deadline. A lost lease is not released |
| Correctness | The lease keeps servers from doing the same work at the same time. It does not keep the writes correct: the Machines of a server that lost the lease can run until they stop after the expiry, and their writes can commit late. A store operation locks the row with `state = From` and checks the conditions, so it applies a transition once. A late failure row does not delay a target, since the Backoff uses only the last failure row of the phase after the last state change. The Machines do not check the term (fencing). Two store writes check the term, and each reads the lease row `FOR SHARE`. The report of an execution environment (`ReportFromEnvironment` of `store/worker/agent`) writes only while the holder and the term of the environment lease hold and it has not expired; otherwise the write is the conflict `agent.StaleLease`. The ready replicas of a replica group report (`store/worker/deployment`) are written only while the lease of the observation job holds so; otherwise none is written. `store/worker/lease` writes the `leases` table, and `store/worker/agent` and `store/worker/deployment` read it for those checks |
| Restart | A panic of the code of a Machine (`Current`, `Candidates` and `Apply` of a Step) and of `RecordFailures` is recovered where it is called. When a routine of the Machines returns or panics otherwise, it is cleaned up at once and the next check starts it again under the same lease. A panic in a check is logged and the next check follows. It does not end before the server stops |
| Notifications | A routine of `store/worker/listen` receives the notifications on a direct connection separate from the pool and sends them on the `Deps.Notifications` channel. The worker app starts it in its own group, and it always runs, whether or not this server holds the lease. Each time it starts to listen, the first time included, it sends a `Connected` notification, and the Reconciler wakes the scan of every Step, since the notifications sent while it did not listen are lost. When the channel closes, the Reconciler scans only on the poll |

## The Reconciler looks up the candidates of each Step on its own and applies them in batches

For each Step, the scan finds the candidates of the Step and splits them into batches whose sizes differ by at most one, one per work routine of the Step, and a work routine handles the batch it receives. Each state has its own limit and routines, so the states do not wait for each other.

A Step whose `Transition.Ordered` is true has no work routine; its scan routine applies. The candidates of one scan are one batch, the next scan runs after it is applied, and a target that arrives meanwhile is read in one order with the targets left over. The rows reach `Apply` in the order of `Candidates`, also when a batch that did not commit is split in halves. The session schedule (`schedule`) declares it: split batches would give the resources to the batch that takes the lock first, not by tier and creation time. Within one batch each placement reads the resources committed at that time, so a resource freed right after an earlier session was passed over for lack of it can go to a later one.

1. Read the rows of the batch at once with `Current`. A target with no row is left out.
2. Run `Apply` once on the rows whose state is `From` of the Step and whose desired state is its `Desired` (for an Action, the rows in its state). A row that moved or whose request changed since the scan is left out; the scan of its Step finds it. When `Apply` does not commit, the batch is split in halves that run again.
3. When a row is `Done`, wake the scans of every Step of the type so the next Step runs without waiting for the poll. On `Stale`, do not wake them, since the writer that moved the row notifies. On `Retry`, try again after the Backoff; on `Wait`, on the next wake-up or poll.

- Each Step has one scan routine and `Options.Workers` work routines, none for an `Ordered` Step. The scan finds the candidates at the start, then after a wake-up (a notification of its type, a `Connected` notification, a handling or a touch) or `Options.PollInterval`, and a further `Options.ScanGap`. Wake-ups that arrive while it waits merge into one. The wait ends sooner when a target an Action left out comes back sooner, so a wake-up does not put that target off for another interval. The time a target comes back is rounded down to a multiple of `Options.PollSlack`, so it is asked for up to that much early, and an interval has about `PollInterval/PollSlack` such times at most, each with a scan and the one that follows its requests. When the targets of one time exceed `Options.Batch`, further scans find the rest, as many as their number needs.
- `Worker.Touch(ids)` and `Worker.TouchType(t)` tell that targets changed outside the database, such as in an execution environment. Each Action of the type stops leaving them out and its scan is woken; a target being handled is asked for once more after the handling. The Steps are not woken. A call returns at once and does nothing before `Run` or for a Machine this server does not run. A touch is a hint: the poll finds the work of a lost one. It does not shorten a Backoff: the first scan after it asks for the target.
- Two work routines of a Step never handle one target at the same time. When the scan finds a target while it is handled, the scan of the Step is woken again after the handling.

| Role | Owner |
|---|---|
| Declare the transition table | The entity (for example `domain/lifecycle.Transitions`) |
| Look up the candidates of each Step and split them into batches, record the failures of a Step that did not commit | Reconciler |
| Decide the result, the failure content of each fact | Step (`worker/machines/<entity>`) |
| Lock of the rows of a batch with `state = From`, precondition (such as checking child rows), effect (update or delete), transition records of the successes and the failures (one `history.Writer.Record`) | Store of the Machine (`store/worker/<entity>`), in one transaction |

- The precondition check and the effect are in the same transaction. A separate read followed by another transaction lets a child row appear in between.
- A transition with `Transition.Removes` deletes the row, and `to_state` of its transition record is `Desired`. `To` is not used then.
- `NewWorker` returns an error when a field of `Deps` is missing. `Register` is called before `Run`, not at the same time. It returns an error after `Run` started, when the `Options` are out of range, when two Steps have the same `(From, Desired, Phase)`, when an Action has the phase of a Step that leaves its state or of another Action of its state, or when the same entity type is registered twice or is the name of a routine.
- `Options.Validate` runs the range checks of `Register`, for the assembly to check its settings. `Worker.Types` returns the registered entity types in the order of `Register`.
- `lifecycle.Transitions` declares `begin_purge` (`deleted`, `purged` → `purging`) and `purge` (`purging`, `purged` → the row is deleted).
- For an entity that uses `lifecycle.Conflicts`, the message of a rejected update says `is deleted`, which fits a deleted and a purged target; that of a rejected delete says `is purged`, and that of a rejected restore `is purged and cannot be restored`.

## Attached entities

| Entity | Machine | Store | Transition table |
|---|---|---|---|
| domain | `worker/machines/domain` (Steps: `begin_purge`, `purge`) | `store/worker/domain` (`BeginPurge`, `Purge`) | `lifecycle.Transitions`. `PurgeCandidates` leaves out a domain that a project or a user still names; when a child appears after the lookup and `Purge` returns that children remain, the `purge` Step returns `Wait` |

## The common observation store keeps the latest value and the history of an external object

`store/common/runtimeobject` (`runtimeobject.Writer`, `New()`) with its values `ObjectKey`, `Object`, `Report` and `ReportResult` reads and writes `runtime_objects` and `runtime_observations` (BEP-1087, "Observation table") in the transaction of the caller. The worker and the API server both import it.

| Method | Caller | Rule |
|---|---|---|
| `Register(ctx, tx, key, target)` | worker, in the transition transaction that decides to request the object; API, on the first report of an object the execution environment created | Inserts the row with no observation. The same key and target is a no-op (`created` false), another target is a `Conflict`. The request after the commit uses the same name, so it is idempotent. A Pod an execution environment creates is registered by the API on its first report |
| `Record(ctx, tx, report)` | API, when it receives a report; worker, when it compares the runtime list with the latest values for missed reports | Locks the object row, then overwrites the latest values only when `At` is newer than `observed_at`, and adds a `runtime_observations` row only when the observed state differs from the previous one. An older or equal report writes nothing, and the time is compared at the microsecond the column keeps. An unknown key returns `Found` false. The caller sends the wake-up after the commit when `Applied` is true, since the state can stay while the content is the condition of a transition (`Changed` tells only that the state changed) |
| `ByTarget`, `Get` | worker, API | The objects of a target and one object by key |
| `PurgeTargets(ctx, tx, targets)` | the purge of the target | Deletes the objects of the targets in the transaction that deletes the targets; the history goes with them by the foreign key |

```go
// A Step or an Action of the worker, in the transaction that decides to request the object.
created, err := rt.Register(ctx, tx, runtimeobject.ObjectKey{Kind: "pod", ID: name}, target.Runtime())

// The API, on a report.
res, err := rt.Record(ctx, tx, runtimeobject.Report{Key: key, State: "running", At: at, Observed: raw})
if res.Applied { /* send the wake-up of res.Target.Type after the commit */ }
```

Use in a Machine:

- Several conditions on one `(From, Desired)`: one Step per `Phase`, in priority order; the store operation of each rechecks the condition and the earlier ones, and `Candidates` leaves out the earlier rows.
- A state that requests an external operation: an `Action` returned by `Actions()`, with `runtimeobject.Writer.Register` in its operation.
- An entity with an owner: `lifecycle.OwnedTransitions()`.
- An entity with no soft delete that takes a purge request on a `ready` row (a registry server, a namespace): `lifecycle.ReadyPurgeTransitions()` (`begin_purge`: `ready`, `purged` → `purging`; `purge`: removes the row). It has no transition from `deleted`; `OwnedTransitions()` is not used, as it carries the `begin_purge` from `deleted`.
- A job with no Machine: `Worker.RegisterRoutine`. A job under the lease of an entity type: `Worker.RegisterTypeRoutine`.
