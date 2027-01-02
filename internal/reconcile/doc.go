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
//   - A Machine handles one entity type. Current reads the rows of a batch. Steps are the
//     transitions of the entity, one Step per transition, told apart by (From, Desired,
//     Phase): several Steps can share (From, Desired) with their own conditions. A Machine
//     and its Steps do not see the lease.
//   - Steps of one (From, Desired) are in the order of Steps, which is their priority. The
//     store operation of a Step checks again, in the transaction of the transition, `state =
//     From`, the condition of the transition and that the row does not meet the condition of
//     an earlier Step; a row that fails a check is Stale. The operation locks the row, then
//     reads the condition in later statements, so a wait for the lock does not leave the other
//     tables read as of before it. The Candidates of a Step leaves out
//     the same rows, so a later Step does not run while an earlier one waits for its retry.
//   - Candidates of a Step returns at most limit targets in its From with its Desired that
//     meet its condition, and leaves out a target whose last failure row of its phase is
//     within the Backoff. That row is the last row of the phase after the last state change
//     of the target (a row whose from_state and to_state differ, a creation included). A
//     failure of another phase does not delay it.
//   - An Action starts an external operation, or changes values a Step or an Action reads,
//     in a state, and changes no state: a Machine that has Actions also implements
//     ActionMachine. An Action has a phase, a state and its own Candidates, and runs in its
//     state whether or not a Step has a transition from it, with any desired state. Its
//     Candidates are the targets with no registration row, with a registration and no first
//     report, or with an observation the spec says to request again, without the targets in
//     skip (applied before the limit) and the targets whose given-up error is stored as an
//     observation. skip are the targets the Action returned Done or Applied for within
//     Options.PollInterval and that were not touched since, up to Options.PollSlack before
//     that time ends; the Reconciler keeps them in memory, a new lease holder asks once more, and the request is idempotent. Applied is returned only when a value really
//     changed, and the value does not make the Action's own condition hold again. Its
//     Apply registers the operation and requests it, and the result comes back as an
//     observation (store/common/runtimeobject) that a Step reads. Done means the external
//     operation was requested and wakes nothing. Applied means values in the database that a
//     Step or an Action reads changed and wakes the scans of the type, with no row moved.
//     Stale, Retry and Wait are as for a Step. A failure of an Action has its state as
//     from_state and to_state. An error an Action gives up on is stored where the entity
//     spec says (an observation of the operation: the observed state, the error code and the
//     message in its runtime_objects row), with Applied. After a failure and a success the
//     Action writes the completion row of its phase (a success row with from_state equal to to_state), so the
//     next failure counts from 1. (From, Desired, Phase) is unique among Steps, so Steps of
//     another Desired may share a phase. The phase of an Action differs from every phase of
//     the Steps that leave its state and of the other Actions of the state; another state may
//     reuse it.
//   - A write that makes another entity type's Machine run commits first, and then
//     `wakeup.Notifier.Notify(type)` sends a NOTIFY in a transaction of its own. The store
//     of the Machine takes the Notifier in its constructor from `worker/app`, and the store
//     operation calls it after the commit; the Step and the Machine do not see it.
//   - A Step runs one store operation for the rows of its transition and returns one Result
//     per row, in order, from the facts the operation returns. It passes the failure
//     content of each fact that stops a row to the operation. The store operation runs the
//     lock of the rows in the state the transition leaves, the precondition, the effect and
//     the records of the successes and the failures (one history.Writer.Record) in one
//     transaction, and does not decide.
//   - Done: the transition finished. Stale: the store operation found no row that is in the
//     state the transition leaves, meets its condition and meets no condition of an earlier
//     Step; the loop treats it as a success. Retry: the transition cannot
//     run yet, and the store operation wrote the failure row; the target is tried again
//     after the Backoff, with no give-up. A repeated failure raises attempts of the last
//     failure row of its phase. There is no retry table. Wait: the transition waits for other work, such
//     as the children of the target, and the store operation wrote nothing; the target is
//     tried again on the next wake-up or poll, with no Backoff. Candidates of a Step that
//     can return Wait leaves out a target whose wait condition still holds, so waiting
//     targets do not fill the limit; Wait is for a condition that changed after the lookup.
//   - An error or a panic of a Step means the operation did not commit. The loop splits a
//     batch of two or more rows in halves that apply again, so one row that keeps failing
//     does not hold back the others; a single row that still fails is recorded through
//     FailureStore, in a separate transaction, with no code.
//   - A Result count other than the rows or an unknown Result kind is a bug of the Step after
//     the operation may have committed; the loop records a failure with no code for each
//     row of that Step.
//   - A failure the loop records is a failure of an attempt that did not move the row, so
//     its from_state and to_state are the state the Step was tried in and its phase names the
//     stage (BEP-1095, "Row whose state stays"). A transition that moved with a failure
//     result, such as a session that gives up and goes to terminating, is a state change row
//     of the store operation with result failure, phase, error code and message, and its
//     from_state and to_state differ. An error or a panic of Candidates or Current is
//     logged, not recorded.
//   - The lease of a type decides which server runs its Machine; it does not fence the writes of
//     a Machine (the report of an execution environment checks the term of its lease,
//     store/worker/agent, and the ready replicas of a replica group report check that of the
//     observation, store/worker/deployment). The Machines of a server that lost the lease can run until they stop
//     after the expiry. A store operation applies a transition once by the lock of the row in
//     the From state.
//     A late failure row does not delay a target, since the Backoff uses only a last
//     failure row whose from_state is the current state.
//   - Release keeps the row and sets `expires_at = now()` on the condition of the holder
//     and the term. The only rows of `leases` that are deleted are the expired leases of the
//     execution environments that no longer exist, so the term of a lease in use only grows.
//   - A Machine that uses only the DB runs under the lease named by its entity type, so the
//     types spread over the servers. A server waits Config.AcquireDelay for each lease it
//     holds or is acquiring before TryAcquire, so of servers that try at the same time the
//     one that holds fewer tends to acquire first; a held lease moves only when it expires
//     or is released. A Machine that calls a
//     runtime environment runs under the lease of that environment (BEP-1087); it is added
//     with the runtime Machines.
//   - Deps.Notifications carries the wake-up notifications. The listener that sends them is
//     a routine of the worker app, apart from the Worker; it sends a Connected
//     notification each time it starts to listen, and the dispatcher wakes every scan then.
//     A notification of a type wakes the scans of every Step of the type.
//   - RegisterWake(t, waker) adds work with no Machine that a notification of t, or a Connected
//     notification, wakes. Wake returns at once, also while the work does not run, so a slow one
//     holds back no other wake-up. A notification of another type does not call it, and its poll
//     finds the work of a lost one. Call it before Run.
//
// Each Step has its own scan, so the states do not wait for each other. The scan of a Step
// splits the candidates it finds into at most Options.Workers batches whose sizes differ by
// at most one, and a work routine of the Step applies it to the batch it receives. A Step
// whose Transition is Ordered has no work routine: its scan routine applies the candidates of
// a scan as one batch and scans again after that, so a target that arrives meanwhile is read
// in one order with the targets left over. The rows reach Apply in the order of Candidates,
// and the halves of a batch that did not commit apply in that order. The order does not hold
// within one batch against what commits while it applies: a later row reads what an earlier
// row did not.
//
// A work routine, or the scan routine of an ordered Step, applies a batch in these steps:
//
//  1. Current reads the rows of the batch. A target with no row, or one that moved or whose
//     request changed since the scan, is left out; the scan of its Step finds it.
//  2. The Step applies once to the rows in its From with its Desired.
//  3. When a row is Done, the scans of every Step of the type are woken so the next Step
//     runs without waiting for the poll. On Stale they are not, since the writer that moved
//     the row notifies.
//
// The loop: `NewWorker(cfg, deps)` returns a Worker, `Register(w, m, opts)` adds a Machine
// before Run, and the Worker is a routine.Routine that every server runs.
//
//   - Every server checks the lease of each type at once and a third of the TTL after each
//     check: TryAcquire when it does not hold it, Renew when it does. The Machine of a type
//     runs only on the server that holds its lease.
//   - TryAcquire false: another server holds it; the next check tries again. Renew false:
//     the lease is lost; the Machine stops and the lease is not released. A Renew error
//     keeps the lease until it expires, the TTL after the last successful TryAcquire or
//     Renew was sent; Renew runs with that time as its deadline. TryAcquire and Release
//     wait at most a third of the TTL.
//   - A panic of the code of a Machine and of RecordFailures is recovered where it is called.
//     When a routine of a Machine returns or panics otherwise, the next check starts the
//     Machine again under the same lease. A panic in a check is logged and the next check
//     runs. The Worker returns only when its context ends; then the Machines stop and the
//     leases are released.
//   - Each Step has a scan routine and Options.Workers work routines, none when its
//     Transition is Ordered. The scan finds the
//     candidates at once, then after a wake-up (a notification of its type, a Connected
//     notification, a handling or a touch) or Options.PollInterval, and a
//     further Options.ScanGap; wake-ups that arrive while it waits merge. The wait ends
//     sooner when a target an Action left out comes back sooner, so a wake-up does not put
//     that target off for another interval. The times are rounded down to multiples of
//     Options.PollSlack, so a target comes back up to that much early, and an interval has
//     about PollInterval/PollSlack of them at most, each with a scan and the one that follows
//     its requests. When the targets of one time exceed Options.Batch, further scans find the
//     rest, as many as their number needs. A target is never handled
//     by two routines of a Step at once; a target the scan finds while it is handled wakes
//     the scan again after the handling.
//   - Worker.Touch(ids) and Worker.TouchType(t) tell that targets changed outside the database,
//     such as in an execution environment. Each Action of the type stops leaving them out and
//     its scan is woken; a target being handled is asked for once more after the handling. The
//     Steps are not woken. A call returns at once and does nothing before Run or for a Machine
//     this server does not run. A touch is a hint: the poll finds the work of a lost one. It
//     does not shorten a Backoff: the first scan after it asks for the target.
//   - When the notification channel closes, the dispatcher stops and the scans run on the
//     poll.
//   - The next attempt time after a failure is `updated_at + Base * 2^(attempts-1)`, at most
//     Max, of the last failure row of the phase of the Step. The failures of the Steps of one
//     state are counted apart: the history merges a failure into the last row of its phase
//     after the last state change when it is a failure with the same state and error code,
//     so `attempts` grows for each Step. A target waits for the scan that follows that time.
//   - Register is called before Run, not at the same time. It returns an error when Run has
//     started, when the Options are out of range,
//     when the entity type is already registered, when two Steps have the same (From,
//     Desired, Phase), or when an Action has the phase of a Step that leaves its state or of
//     another Action of its state. NewWorker returns an error for an empty holder, a lease TTL that is not
//     positive, a negative acquire delay or a missing Deps field.
//     Options.Validate runs the range checks of Register; Worker.Types returns the
//     registered entity types in the order of Register.
//   - RegisterRoutine(name, job) adds work with no Machine, such as a periodic job, under
//     the lease name. It runs only on the server that holds the lease, as a Machine does: the
//     lease is acquired, renewed and released the same way, and a return or a panic of the job
//     while the lease is held starts it again at the next check. The name differs from the
//     other routine names and from the entity types of the Machines. Call it before Run.
//   - RegisterTypeRoutine(t, job) adds a routine to the lease of the entity type t, whose Machine
//     is registered: it starts with the Machine when the server takes the lease and its context
//     ends with it. It returns when its context ends. Call it after Register of t and before Run.
//   - RegisterLeasedSet(LeasedSet) adds a set of jobs whose leases are not known when the Worker
//     is built, such as one lease for each registered execution environment. Every Interval it
//     calls Names, and for each name it holds or tries to hold that lease as RegisterRoutine does.
//     While it holds the lease it runs the job Job builds from the lease it acquired, so the job
//     knows the term and can condition its writes on it. A name that Names no longer lists is
//     stopped and its lease released; a name that is the name of a Machine type or a routine is
//     refused. Call it before Run.
//   - Time comes from Deps.Clock (SystemClock in production).
package reconcile
