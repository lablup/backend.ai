# store/postgres: Guardrails

The layer and import rules of the store are in `internal/AGENTS.md`. The rules of a package below this directory are in its own `AGENTS.md`:

| Package | Content |
|---|---|
| `service/AGENTS.md` | The store of the API server: the order of one operation, and `rbac`, `audit`, `graph`, `history` that only this store calls |
| `ops/AGENTS.md` | The spec families an entity declares and the write functions that run them (create, update, purge, relation) |
| `search/AGENTS.md` | The search frame: `Spec`, `Cond`, scope, page, total, order |
| `writepos/AGENTS.md` | The write positions (user LSN, permission LSN) a read on a standby has to see |
| `wakeup/AGENTS.md` | The wake-up `NOTIFY` that tells a reconciler of the worker, after a commit, that an entity type has work |

## Reconcile stores

The worker's store packages are under `reconcile/` and implement the interfaces of `internal/reconcile`.

| Package | Implements | Table |
|---|---|---|
| `reconcile/lease` | `reconcile.LeaseStore` | `leases` |
| `reconcile/retry` | `reconcile.RetryStore` | `reconcile_retries` |
| `reconcile/<entity>` | the `reconcile.Machine` of an entity (`Apply` runs one transition in one transaction) | the entity tables |

- `reconcile_retries` is an internal table with one row per target and no foreign key. The API does not return it, and the transaction of the `Removes` transition of the target deletes its row.
- `RecordFailure`, `Clear` and `Apply` write with the lease term in the condition.

## Read targets

BEP-1094. `Options.StandbyURL` is optional: without it `OpenPools` returns the primary pool alone and every read runs on it. The manager opens `Pools` and runs `Pools.Watch` in its routine group; the worker uses `Open` and never reads a standby.

- An operation declares a `ReadTarget`. The zero value `ReadPrimary` is the default; an operation that declares nothing, and every write, read in a write, authentication, single-row read, `node(s)` and subscription read, reads from the primary. Declare `ReadStandby` or `ReadStandbyPermissionOnly` only for an operation BEP-1094 lists as a standby read.
- `ReadStandbyPermissionOnly` is for the data that may be late for the requesting user (history, audit record, login history, usage and period statistics, export, dashboard counts): it checks the permission position only.
- `Pools.Pick(target, Positions)` returns the standby only for `ReadStandby` (both positions) or `ReadStandbyPermissionOnly` (the permission position) when `Replay.Covers` holds: the record is fresh (not older than `StandbyMaxLag`), the standby does not lag, and it replayed both `Positions.User` and `Positions.Permission`. Every other case, a lost connection included, is the primary.
- `Pools.Probe` reads the replay lag of the standby on the primary (`pg_stat_replication.replay_lag` of the connection whose `application_name` is `Options.StandbyApplicationName`, required with `StandbyURL`), then the replay position of the standby, and calls `Replay.Observe(replayed, lag)`. A NULL lag is zero: PostgreSQL shows NULL for a standby that caught up with no write. The standby lags when the lag is over `StandbyMaxLag`. A standby with no row in `pg_stat_replication`, one that cannot be read, or one that is not in recovery (promoted) discards the record through `Replay.Invalidate`, so reads stay on the primary until the next successful probe.
- The role of the primary pool needs `pg_monitor`: without it PostgreSQL shows a NULL lag, which reads as no lag. `Probe` checks the membership with `pg_has_role` before the first lag read and remembers a confirmed one. Without it, or when the check fails, `Probe` discards the record and returns an error (`Watch` logs one warning), so the standby is not used; the next probe checks again, so a grant needs no restart. The server starts either way.
- A read runs in a `REPEATABLE READ READ ONLY` transaction, with the permission decision in it, on the pool `Pools.Pick` returns. `service/operate` opens it (`service/AGENTS.md`); the positions come from `requestctx.WritePositionsFrom`, which the `api/middleware` `WritePositions` middleware fills after authentication from `writepos.Recorder.Read`. A request with no positions in its context reads from the primary, so a standby is never read without checking them.
- Targets of `service/history`: `AdminSearch`, `ScopedSearch`, `AdminCursorSearch` and `ScopedCursorSearch` are `ReadStandbyPermissionOnly`.
- Targets of `service/domain`: `AdminSearch`, `AdminAggregate`, `AdminSearchRegistries` and `ListRegistries` are `ReadStandby`, and `Get`, `BulkGet` and `BulkGetRegistries` are `ReadPrimary` (single get and `nodes` read the primary, BEP-1094).
- Not here yet: waiting for the replay and the error response of a period statistic or an export, and the one retry on the primary after the standby cancels a query.

## Store generation

| Source | Generated | Command |
|---|---|---|
| `migrations/*.sql`, the `column:` overrides of `sqlc.yaml` | `schema/tables.go` | `go generate ./...` runs `tools/dbschema`, which reads the Up sections of the migrations and `sqlc.yaml` without a database |
| `sqlc.yaml`, `**/queries.sql` | `internal/sqlgen` (package `sqlgen`) next to each `queries.sql` | `go tool sqlc generate -f sqlc.yaml` (sqlc is pinned by the `tool` directive in `go.mod`) |

- `schema/tables.go` holds `Table` and `schema.Col[T]` constants only: a table is `Domains`, a column is `<Table><Column>` (`DomainsName`) holding `table.column`.
- T is the Go type of the column in `sqlc.yaml` (`entity.DomainName`), or else the Go type of its SQL type (`uuid.UUID`, `string`, `bool`, `int32`, `time.Time`, jsonb `[]byte`, text[] `[]string`, numeric `pgtype.Numeric`). No column is `any`, and an unknown SQL type fails the generation. `Eq` takes a comparable T, so a jsonb or array column does not compile there.
- A new table or column appears with its migration.
- `sql/doc.go` holds the `go:generate` line. Run `go generate ./...` after a change to a `queries.sql` and commit its `internal/sqlgen`; `generate-diff` fails on a difference.

## Query rules

- Each store owns one `queries.sql` and its generated package `internal/sqlgen` in its own directory: `graph/`, `service/<entity>/`, `reconcile/<entity>/`. `sqlc.yaml` has one `sql:` entry per store (shared settings are anchors of the first entry, `sqlc/db-prepare` is on every entry). Only the store imports its `internal/sqlgen`. `TestQueriesAreListed` (`-short`) fails on a `queries.sql` without an entry and on an entry without a file.
- `service/<entity>` is the store the API server uses (the name is the server, not a layer); `reconcile/<entity>` is the store of the worker. Packages of different entities under `service/` and under `reconcile/` do not import each other; the `bai` analyzer `siblingimport` checks it.
- A query name is the store method name: `Create<Entity>`, `Get<Entity>`, `Lookup<Entity>` (by natural key), `Lock<Entity>` (reads the row with `FOR UPDATE` to serialize the writes of one entity), `Update<Entity>` (user-editable fields only, never intent or status), `SoftDelete<Entity>`, `Restore<Entity>`, `RequestPurge<Entity>`. Each is one UPDATE whose WHERE holds the state it needs (a soft delete `state = 'ready'`, a restore `state = 'deleted'`, a purge request `state = 'deleted'`, all with `desired_state IS NULL`); a request that matches no row is a repeat or a conflict, and the guard of the ops spec names the conflict (`internal/domain/lifecycle`). Write no other lookup.
- The permission graph file `graph/queries.sql` is the exception: its names are `<Verb><Row>` with the verbs `Insert`, `Upsert`, `Select` and `Delete` on the graph rows (`InsertGraphNode`, `UpsertScopeMemberships`).
- Admin search, scoped search and aggregate are not sqlc queries; the search frame (`search`) builds them.
- Write parameters as named arguments (`@name`, or `sqlc.arg(name)` and `sqlc.narg(name)` where a cast or nullability needs it), never `$N`. `TestQueriesUseNamedArgs` (`-short`) fails on a positional parameter in every `queries.sql` and in `testdata/queries/`.
- Call a generated query with the pool or transaction as the `db` argument: `sqlgen.New().GetDomain(ctx, db, id)`. A uuid column maps to `github.com/google/uuid.UUID`, except the typed columns below.
- `sqlc.yaml` sets `omit_unused_structs: true` (`models.go` of a store holds only the types its queries use) and `analyzer.database: false`, so generation needs no database.

## Typed columns

The Go types of ids and names are in `internal/AGENTS.md` ("Typed ids and names").

- `sqlc.yaml` types the columns with `column:` overrides in the settings shared by every entry: the id of a domain and of a user, the columns that refer to them by a foreign key, the domain name and the columns that refer to it. A nullable column has `pointer: true`. The same overrides give T of `schema.Col[T]`, so the sqlc type and the search type of a column come from one list.
- `go test -short ./tools/dbschema` fails when a foreign key to a typed id or name has no override or the wrong `pointer`. For a new entity type, add its id and name columns to `typedRoots` in that test and the overrides to `sqlc.yaml`. A column that holds the id or name without a foreign key gets an override when a query uses it.
- An array argument: sqlc generates `[]uuid.UUID` for `ANY(@ids::uuid[])`. Keep the cast; without it sqlc generates the type of one element. A store method takes `[]DomainID` and converts it at the sqlc call.
- `TestTypedValuesFollowTheColumns` (`sql`) builds code with a wrong type and checks that the compiler rejects it.

## Checks

- `sqlc vet` checks the queries against a database with the migrations applied: `sqlc/db-prepare` (the query is valid).
- `TestVetQueriesNoSeqScan` reads the `queries.sql` of every `sqlc.yaml` entry through `sqlc generate` (JSON output), plans each query with `EXPLAIN (GENERIC_PLAN, FORMAT JSON)` and sequential scans turned off, and fails on a `Seq Scan` at any step of the plan (CTE, subquery, join). A CEL rule of `sqlc.yaml` cannot recurse, so there is none. A query that must scan a table takes the comment `/* @sqlc-vet-disable */`. A full index scan that only filters (no `Index Cond`) is not a `Seq Scan` and passes.
- The tests are in `sql` and run with a database: in the `sql-check` job of the pull request gate, in the `test` job on a push to `v2`, and locally with `TEST_DATABASE_URL`. `TestSeqScanDeepSteps` runs the check on `testdata/seqscan` (a scan in a CTE, a subquery and a deep join fails; an indexed deep plan and a disabled query pass). `TestVetQueries` vets every entry.
- To vet by hand, set `SQLC_VET_DATABASE_URL` to a migrated database and run `go tool sqlc vet -f sqlc.yaml`.
- `tools/dbschema` follows CREATE TABLE, DROP TABLE and ALTER TABLE (ADD, DROP and RENAME COLUMN, RENAME TO). Another statement form leaves the constants wrong; `tools/dbschema` `TestMatchesDatabase` compares them with the database and fails then.
