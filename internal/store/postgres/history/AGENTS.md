# store/postgres/history: Guardrails

- `history` writes the `request` rows of `transition_history`. `Writer.RecordDesiredState(ctx, tx, DesiredStateChange)` takes the transaction of the operation, so the row commits with the change it records, and the user of the context is the actor.
- The caller records only a change that happened: a request that finds the entity in the asked state has no row.
- `transition_history` is partitioned by month on `created_at`. The migration creates the partitions of 2026-01 to 2028-12; a row outside them is rejected.
- `Reader.List(ctx, tx, target, page)` returns a page of the rows of a target, the newest first, with the total (`lifecycle.HistoryEntry`). It decides no permission: the store reads it in the transaction of its gate. The limit is at most `lifecycle.MaxHistoryLimit`; a history read declares `ReadStandbyPermissionOnly` (`store/postgres/AGENTS.md`, "Read targets").
