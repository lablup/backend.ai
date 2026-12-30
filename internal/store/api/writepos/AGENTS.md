# store/api/writepos: Guardrails

`writepos` records the WAL position (LSN) of a committed write, for BEP-1094. Tables: `user_write_positions` (one row per user, removed with the user) and `permission_write_position` (one row, seeded with `0/0`).

`Recorder` has two public methods: `Record` records the position after a commit and `Read` reads the positions of a user for a request after authentication.

`Recorder.Record(ctx, db, Written)`: after the commit, on the primary, it reads `pg_current_wal_lsn()` and stores it as the user position and, with `Written.Permission`, as the permission position, each only when greater than the stored one.

A failure is logged and not returned: the write already succeeded.

- Call `Record` after the transaction commits, never inside it, and with the primary pool.
- `store/api/pipeline` calls `Record` after the commit of every write, with the acting user and the permission mark of the graph (`graph/AGENTS.md`). A write that rolls back records nothing.
- Record the user position on every write of the requesting user and on a login. A token use and a session extension record neither position.
- The write of the permission graph (a membership, a share or a role change) marks the permission position; a provision, the created_in and the relation of an entity creation (`row.LinkCreated`) do not.
- `Recorder.Read(ctx, db, user)` reads the two positions of a user on the primary (`GetWritePositions`). The positions middleware calls it after authentication and puts the result in the context (`requestctx.WithWritePositions`). A user with no row has the user position `0/0`.
- The standby decision is `db.Pools.Pick` (`store/common/db/AGENTS.md`, "Read targets").
