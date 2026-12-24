# store/common/history: Guardrails

`history` writes the rows of `transition_history` that the API causes.

- `Writer.RecordDesiredState(ctx, tx, DesiredStateChange)` writes a `desired_state` row (a purge request, `from` is NULL).
- `Writer.RecordState(ctx, tx, StateChange)` writes a `state` row for a state the API changed (a soft delete, a restore) or for the first state of a created entity (`From` empty, a NULL `from_state`).
- A `StateChange` also carries `Result`, `Phase`, `ErrorCode` and `Message`: a worker transition that moved with a failure result, or the completion row of a stage (`From` equal to `To`, a success with a `Phase`).
- Each takes the transaction of the operation, so the row commits with the change it records.
- The actor comes from `requestctx.ActorFrom`: a user is `actor_type` `user` with the requesting user's id, the worker is `actor_type` `worker` with no actor id; the table checks that the two columns agree.
- A context with no actor is an `Internal` error and writes no row; there is no fallback to the worker.
- `Writer.Record(ctx, tx, Changes{States, Failures})` writes the `state` rows of many targets at once. `RecordState` is `Record` with one change.
- A target appears at most once in one call; otherwise it is an `Internal` error.
- A `Failure` is an attempt that did not move the row (`from_state` equal to `to_state`, the state in `State`), written with `result` `failure`, `phase`, `error_code`, `message` and `attempts` 1.
- A failure merges when the last row of the target that is a state change (`from_state` and `to_state` differ, a NULL `from_state` included) or has its phase is a failure with the same phase, state and error code (the merge of BEP-1095). A merge raises `attempts` and replaces the message.
- So a failure or a completion row of another phase in between does not break the merge and the attempts grow for each phase. A completion row ends the count of its phase only.
- For the failures, `Record` locks the row each one is compared with (the last state change or row of its phase), `FOR UPDATE` in the order of the target ids.
- The arrays are zipped with `unnest` in the select list, since sqlc does not take a multi-argument `unnest`.
- The caller records only a change that happened: a request that finds the entity in the asked state has no row.
- `transition_history` is partitioned by month on `created_at`. The migration creates the partitions of 2026-01 to 2028-12; a row outside them is rejected.
- The search of `transition_history` is `store/api/history` (`historystore`), not this package: the searches take the entity type of the target as an argument, and the rows stay after the target is purged.
