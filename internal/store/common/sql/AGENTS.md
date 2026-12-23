# store/common/sql: Guardrails

The generation, the query rules, the typed columns and the checks of the SQL of every store. This package holds their tests and the `go:generate` line.

## Store generation

| Source | Generated | Command |
|---|---|---|
| `migrations/*.sql`, the `column:` overrides of `sqlc.yaml` | `common/schema/tables.go` | `go generate ./...` runs `tools/dbschema`, which reads the Up sections of the migrations and `sqlc.yaml` without a database |
| `sqlc.yaml`, `**/queries.sql` | `internal/sqlgen` (package `sqlgen`) next to each `queries.sql` | `go tool sqlc generate -f sqlc.yaml` (sqlc is pinned by the `tool` directive in `go.mod`) |

- `common/schema/tables.go` holds `Table` and `schema.Col[T]` constants only: a table is `Domains`, a column is `<Table><Column>` (`DomainsName`) holding `table.column`.
- T is the Go type of the column in `sqlc.yaml` (`entity.DomainName`), or else the Go type of its SQL type (`uuid.UUID`, `string`, `bool`, `int32`, `time.Time`, jsonb `[]byte`, text[] `[]string`, numeric `pgtype.Numeric`).
- No column is `any`, and an unknown SQL type fails the generation. `Eq` takes a comparable T, so a jsonb or array column does not compile there.
- A new table or column appears with its migration.
- `common/sql/doc.go` holds the `go:generate` line. Run `go generate ./...` after a change to a `queries.sql` and commit its `internal/sqlgen`; `generate-diff` fails on a difference.

## Query rules

- Each store owns one `queries.sql` and its generated package `internal/sqlgen` in its own directory: `common/graph/`, `store/api/<entity>/`, `store/worker/<entity>/`. Only the store imports its `internal/sqlgen`.
- `sqlc.yaml` has one `sql:` entry per store: shared settings are anchors of the first entry, `sqlc/db-prepare` is on every entry.
- `TestQueriesAreListed` (`-short`) fails on a `queries.sql` without an entry and on an entry without a file.
- `store/api/<entity>` is the store the API server uses (the name is the server, not a layer); `store/worker/<entity>` is the store of the worker. Packages of different entities under `store/api/` and under `store/worker/` do not import each other; the `bai` analyzer `siblingimport` checks it.
- A query name is the store method name: `Create<Entity>`, `Get<Entity>`, `Lookup<Entity>` (by natural key), `Lock<Entity>` (reads the row `FOR UPDATE` to serialize the writes of one entity), `Update<Entity>`, `SoftDelete<Entity>`, `Restore<Entity>`, `RequestPurge<Entity>`. Write no other lookup.
- `Update<Entity>` changes user-editable fields only, never intent or status.
- `SoftDelete`, `Restore` and `RequestPurge` are each one UPDATE whose WHERE holds the state it needs, with `desired_state IS NULL`: soft delete `state = 'ready'`, restore and purge request `state = 'deleted'`.
- A request that matches no row is a repeat or a conflict, and the guard of the ops spec names the conflict (`internal/domain/lifecycle`).
- The permission graph file `common/graph/queries.sql` is the exception: its names are `<Verb><Row>` with the verbs `Insert`, `Upsert`, `Select` and `Delete` on the graph rows (`InsertGraphNode`, `UpsertScopeMemberships`).
- Global search, scoped search and aggregate are not sqlc queries; the search frame (`store/api/search`) builds them.
- Write parameters as named arguments (`@name`, or `sqlc.arg(name)` and `sqlc.narg(name)` where a cast or nullability needs it), never `$N`. `TestQueriesUseNamedArgs` (`-short`) fails on a positional parameter in every `queries.sql` and in `testdata/queries/`.
- Call a generated query with the pool or transaction as the `db` argument: `sqlgen.New().GetDomain(ctx, db, id)`. A uuid column maps to `github.com/google/uuid.UUID`, except the typed columns below.
- `sqlc.yaml` sets `omit_unused_structs: true` (`models.go` of a store holds only the types its queries use) and `analyzer.database: false`, so generation needs no database.

## Typed columns

The Go types of ids and names are in `internal/AGENTS.md` ("Typed ids and names").

- `sqlc.yaml` types the columns with `column:` overrides in its top-level `overrides.go.overrides`, which applies to every entry. Do not put them in the shared `&go` settings: each entry would repeat them and the YAML alias limit of sqlc fails the parse.
- The overrides give the id of each entity that has a table and the columns that refer to it by a foreign key, the domain name and the columns that refer to it.
- A nullable column has `pointer: true`. The same overrides give T of `schema.Col[T]`, so the sqlc type and the search type of a column come from one list.
- `go test -short ./tools/dbschema` fails when a foreign key to a typed id or name has no override or the wrong `pointer`. It follows the table, column and constraint renames and the dropped constraints of the migrations.
- For a new entity type, add its id and name columns to `typedRoots` in that test and the overrides to `sqlc.yaml`.
- A column that holds the id or name without a foreign key gets an override when a query uses it.
- An array argument: sqlc generates `[]uuid.UUID` for `ANY(@ids::uuid[])`. Keep the cast; without it sqlc generates the type of one element. A store method takes `[]DomainID` and converts it at the sqlc call.
- `TestTypedValuesFollowTheColumns` (`common/sql`) builds code with a wrong type and checks that the compiler rejects it.

## Checks

- `sqlc vet` checks the queries against a database with the migrations applied: `sqlc/db-prepare` (the query is valid).
- `TestVetQueriesNoSeqScan` reads the `queries.sql` of every `sqlc.yaml` entry through `sqlc generate` (JSON output), plans each query with `EXPLAIN (GENERIC_PLAN, FORMAT JSON)` and sequential scans turned off, and fails on a `Seq Scan` at any step of the plan (CTE, subquery, join).
- There is no CEL rule for it in `sqlc.yaml`, which cannot recurse.
- A query that must scan a table takes the comment `/* @sqlc-vet-disable */`. A full index scan that only filters (no `Index Cond`) is not a `Seq Scan` and passes.
- The tests are in `common/sql` and run with a database: in the `sql-check` job of the pull request gate, in the `test` job on a push to `v2`, and locally with `TEST_DATABASE_URL`. `TestVetQueries` vets every entry.
- `TestSeqScanDeepSteps` runs the check on `testdata/seqscan`: a scan in a CTE, a subquery and a deep join fails; an indexed deep plan and a disabled query pass.
- To vet by hand, set `SQLC_VET_DATABASE_URL` to a migrated database and run `go tool sqlc vet -f sqlc.yaml`.
- `tools/dbschema` follows CREATE TABLE, DROP TABLE and ALTER TABLE (ADD, DROP and RENAME COLUMN, RENAME TO, ADD and DROP CONSTRAINT, RENAME CONSTRAINT). Another statement form leaves the constants wrong; `tools/dbschema` `TestMatchesDatabase` compares them with the database and fails then.
