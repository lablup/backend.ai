# store/postgres/history: Guardrails

- `history` writes the rows of `transition_history` that the API causes: `Writer.RecordDesiredState(ctx, tx, DesiredStateChange)` writes a `desired_state` row (a purge request, `from` is NULL), and `Writer.RecordState(ctx, tx, StateChange)` writes a `state` row for a state the API changed (a soft delete, a restore). Each takes the transaction of the operation, so the row commits with the change it records, and the user of the context is the actor (`actor_type` `user` with the user id); a context with no principal is a worker (`actor_type` `worker`, no actor id), and the table checks that the two columns agree.
- The caller records only a change that happened: a request that finds the entity in the asked state has no row.
- `transition_history` is partitioned by month on `created_at`. The migration creates the partitions of 2026-01 to 2028-12; a row outside them is rejected.
- The search of `transition_history` is `service/history` (`historystore`), not this package: the searches take the entity type of the target as an argument, and the rows stay after the target is purged.
