# store/common/db: Guardrails

Package `db` opens the pools and the LISTEN connection, translates errors and holds the replay positions.

## Read targets

BEP-1094. `Options.StandbyURL` is optional: without it `OpenPools` returns the primary pool alone and every read runs on it. The manager opens `Pools` and runs `Pools.Watch` in its routine group; the worker uses `Open` and never reads a standby.

- An operation declares a `ReadTarget`. The zero value `ReadPrimary` is the default.
- An operation that declares nothing, and every write, read in a write, authentication, single-row read, `node(s)` and subscription read, reads from the primary.
- Declare `ReadStandby` or `ReadStandbyPermissionOnly` only for an operation BEP-1094 lists as a standby read.
- `ReadStandbyPermissionOnly` is for the data that may be late for the requesting user (history, audit record, login history, usage and period statistics, export, dashboard counts): it checks the permission position only.
- `Pools.Pick(target, Positions)` returns the standby only for `ReadStandby` (both positions) or `ReadStandbyPermissionOnly` (the permission position) when `Replay.Covers` holds; every other case, a lost connection included, is the primary.
- `Replay.Covers`: the record is fresh (not older than `StandbyMaxLag`), the standby does not lag, and it replayed both `Positions.User` and `Positions.Permission`.
- `Pools.Probe` reads the replay lag of the standby on the primary (`pg_stat_replication.replay_lag` of the `application_name` `Options.StandbyApplicationName`, required with `StandbyURL`), then the replay position of the standby, and calls `Replay.Observe(replayed, lag)`.
- A NULL lag is zero (PostgreSQL shows NULL for a standby that caught up with no write). The standby lags when the lag is over `StandbyMaxLag`.
- A standby with no row in `pg_stat_replication`, one that cannot be read, or one that is not in recovery (promoted) discards the record through `Replay.Invalidate`, so reads stay on the primary until the next successful probe.
- The role of the primary pool needs `pg_monitor`: without it PostgreSQL shows a NULL lag, which reads as no lag.
- `Probe` checks the membership with `pg_has_role` before the first lag read and remembers a confirmed one.
- Without it, or when the check fails, `Probe` discards the record and returns an error (`Watch` logs one warning), so the standby is not used. The next probe checks again, so a grant needs no restart. The server starts either way.
- A read runs in a `REPEATABLE READ READ ONLY` transaction, with the permission decision in it, on the pool `Pools.Pick` returns. `store/api/pipeline` opens it (`store/api/pipeline/KNOWLEDGE.md`).
- The positions come from `requestctx.WritePositionsFrom`, which the `api/middleware` `WritePositions` middleware fills after authentication from `writepos.Recorder.Read`.
- A request with no positions in its context reads from the primary, so a standby is never read without checking them.
- Targets of `store/api/history`: `GlobalSearch`, `ScopedSearch`, `GlobalCursorSearch` and `ScopedCursorSearch` are `ReadStandbyPermissionOnly`.
- Targets of `store/api/domain`: `GlobalSearch`, `GlobalAggregate`, `RegistryStore.GlobalSearch` and `RegistryStore.List` are `ReadStandby`, and `Get`, `BulkGet` and `RegistryStore.BulkGet` are `ReadPrimary` (single get and `nodes` read the primary, BEP-1094).
- Not here yet: waiting for the replay and the error response of a period statistic or an export, and the one retry on the primary after the standby cancels a query.
