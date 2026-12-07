# store/postgres/writepos: Guardrails

`writepos` records the WAL position (LSN) of a committed write, for BEP-1094. Tables: `user_write_positions` (one row per user, removed with the user) and `permission_write_position` (one row, seeded with `0/0`).

| Function | Does |
|---|---|
| `Writer.AfterCommit(ctx, db, Written)` | After the commit, on the primary: reads `pg_current_wal_lsn()` and records the user position and, with `Written.Permission`, the permission position. A failure is logged and not returned: the write already succeeded |
| `Writer.RecordUser`, `Writer.RecordPermission` | Store an LSN only when it is greater than the stored one |
| `Writer.Read(ctx, db, user)` | Both positions as `postgres.Positions`, for an authentication query on the primary. A user without a row has position 0 |
| `Writer.Current` | `pg_current_wal_lsn()` of the primary |

- Call `AfterCommit` after the transaction commits, never inside it, and with the primary pool.
- Record the user position on every write of the requesting user and on a login. Record the permission position on a change of a role, a membership, a share or an ownership transfer, not on an entity creation. A token use and a session extension record neither.
- The standby decision is `postgres.Pools.Pick` (`store/postgres/AGENTS.md`, "Read targets").
