# store/common/wakeup: Guardrails

`wakeup` is the wake-up of BEP-1087: after a write commits that a reconciler has to act on, the API server sends `NOTIFY` on `Channel` (`reconcile`) with an `entity.Type` as the payload. The worker listens on `Channel` (its own package imports the constant). `Options.Channel` names another channel and `Notifier.NotifyPayload(string)` marks a string payload, for a wake-up of the same shape (`store/api/entityext`).

- A notification is a hint. The periodic check of the worker is the guarantee, so a lost one only delays the work.
- `Notifier.Notify(t)` marks the type and returns at once. It never waits on the database.
- `Notifier.Run(ctx)` ticks every `Options.Interval` (default 50ms) and, on each tick, sends one `pg_notify` for each type marked since the last tick (none when nothing is marked), on the primary pool in its own transaction. Marks of one type in the same tick window are one notification; a request just before and one just after a tick are two. `manager/app` starts `Run` in its `routine.Group`; this package does not import `routine`.
- A failure to send is logged as a warning and does not change the result of the request. A mark made while `Run` is not running waits for it; a mark still pending when `Run` ends is dropped.
- Call `Notify` after the commit, only for a request that changed the state a reconciler reads: a repeated request that changed nothing does not call it. The API server takes the notifier as `standard.Waker` (`store/api/standard`), which calls it.
