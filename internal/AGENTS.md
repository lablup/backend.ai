# Go server layers

The manager and the worker are built from the layers below. A request flows from the top layer to the bottom one (api, store, domain), and every layer exchanges `domain` types. The import rules are enforced by golangci-lint `depguard` (`.golangci.yml`); a test file is outside them.

## Layers

| Layer | Packages (under `internal/`) | Does | Does not | Defines |
|---|---|---|---|---|
| HTTP | `manager/app` (`routes.go` registers the REST tags and the GraphQL endpoint under `/api`), `api/middleware` | listen, request id, log, panic recovery, authentication that puts `rbac.Principal` in the context | decide an operation | none |
| api | `api/rest/<tag>`, `api/graphql/resolver`, `api/compat`, `api/pageinput`, `api/rest/problem`, `api/validate` | convert generated types and `domain` types, convert page arguments, check the `validate` tags of the input, map `errcode` to a response | check permission, write SQL, hold a business rule | the interface of the operations it calls (the store implements it) |
| store | `store/postgres`, `store/postgres/service/<entity>`, `search`, `graph` (`Writer`), `rbac` (`rbacstore`, `Gate`), `audit`, `schema`, `<store>/internal/sqlgen` | one entity operation as one transaction: permission decision, guard, write, graph write, audit, intent, NOTIFY; query; error translation | hold a business rule | none |
| domain | `domain/entity`, `domain/<entity>`, `domain/rbac`, `query`, `patch`, `errcode` | the types every layer uses and the pure rules (read in the store, compute in a domain function, write in the store) | open a transaction, run SQL, call outside | none |

- Only the `app` packages and the reconcile and runtime base packages import `internal/routine`; `depguard` denies it in the other layers.
- A service layer exists only for a synchronous call to an outside system. There is none now; add `service/<entity>` with its own `depguard` rule when the first one appears.
- The package name of an entity subpackage carries the layer suffix (`domainstore`, `domainsrest`, `domainasm`), so it does not collide with the `domain` type package.
- `api/rest/<tag>/gen`, `api/graphql/gen`, `store/postgres/**/internal/sqlgen` and `store/postgres/schema` are generated. Do not edit them. How the SQL ones are generated is in "Store generation" below. How the API code is generated and registered is in `api/AGENTS.md`.
- `api/frametest` is the test entity of the API frame. Do not import it outside test files.

## Assembly

| Package | Role | May import |
|---|---|---|
| `cmd/<binary>` | `main` only. Calls `app.Main` | `internal/<binary>/app` |
| `internal/<binary>/app` | Options → Complete → New, Start, Stop, Main | implementations, `assembly`, the generated GraphQL executor |
| `internal/assembly/<entity>` | builds store → REST handler of an entity | `domain`, `api`, `store/postgres` |
| `internal/routine` | `Group`: starts every goroutine with a context, joins them, turns a panic into an error (wraps `golang.org/x/sync/errgroup`) | standard library, `golang.org/x/sync/errgroup` |

- Read every setting into `Options`, check it in `Options.Complete`, and pass the completed value down as an argument. A layer package takes only its own `Options` or `Config`.
- Construction: shared dependencies (the pool, `rbacstore.Gate`, `audit.Recorder`, `graph.Writer`) are built once in `app` or `assembly` and injected through a `Deps` struct. A store builds its own objects (sqlc `Queries`, a searcher, a `search.Spec`) in its constructor. No method constructs an object.
- Use no DI library, no `init()` registration and no global service. `go tool lint run` enforces the last two.
- A new layer package gets a `doc.go` with its contract. Do not change a `depguard` rule to make an import pass; move the type or the code.
- A test of a package with a database uses `dbtest.New` and is skipped under `-short`.

## Store generation

| Source | Generated | Command | Rule |
|---|---|---|---|
| `migrations/*.sql`, the `column:` overrides of `sqlc.yaml` | `store/postgres/schema/tables.go` | `go generate ./...` runs `tools/dbschema`, which reads the Up sections of the migrations and `sqlc.yaml` without a database | `Table` and `schema.Col[T]` constants only: a table is `Domains`, a column is `<Table><Column>` (`DomainsName`) holding `table.column`. T is the Go type of the column in `sqlc.yaml` (`entity.DomainName`), or else the Go type of its SQL type (`uuid.UUID`, `string`, `bool`, `int32`, `time.Time`, jsonb `[]byte`, text[] `[]string`, numeric `pgtype.Numeric`). No column is `any`, an unknown SQL type fails the generation, and `Eq` takes a comparable T, so a jsonb or array column does not compile there. A new table or column appears with its migration |
| `sqlc.yaml`, `store/postgres/**/queries.sql` | `internal/sqlgen` (package `sqlgen`) next to each `queries.sql` | `go tool sqlc generate -f sqlc.yaml` (sqlc is pinned by the `tool` directive in `go.mod`) | `go generate ./...` must leave no difference; `generate-diff` checks it |

Query rules:

- Each store owns one `queries.sql` and its generated package `internal/sqlgen` in its own directory: `store/postgres/graph/`, `store/postgres/service/<entity>/`, `store/postgres/reconcile/<entity>/`. `sqlc.yaml` has one `sql:` entry per store (shared settings are anchors of the first entry, `sqlc/db-prepare` is on every entry). Only the store imports its `internal/sqlgen`. `TestQueriesAreListed` (`-short`) fails on a `queries.sql` without an entry and on an entry without a file.
- `store/postgres/service/<entity>` is the store the API server uses (the name is the server, not a layer); `store/postgres/reconcile/<entity>` is the store of the worker. Packages of different entities under `service/`, under `reconcile/` and under `domain/` (except `entity`, `query`, `patch`, `errcode`, `rbac`) do not import each other; the `bai` analyzer `siblingimport` checks it.
- A query name is the store method name: `Create<Entity>`, `Get<Entity>`, `Lookup<Entity>` (by natural key), `Update<Entity>` (user-editable fields only, never intent or status), `SoftDelete<Entity>`, `Restore<Entity>`, `Purge<Entity>`. `SoftDelete`, `Restore` and `Purge` set only fixed values (for example `intent` active to deleted) and put the allowed transition in the WHERE clause. Write no other lookup. The permission graph file `graph/queries.sql` is the exception: its names are `<Verb><Row>` with the verbs `Insert`, `Upsert`, `Select` and `Delete` on the graph rows (`InsertGraphNode`, `UpsertScopeMemberships`).
- Admin search, scoped search and aggregate are not sqlc queries; the search frame (`store/postgres/search`) builds them.
- Write parameters as named arguments (`@name`, or `sqlc.arg(name)` and `sqlc.narg(name)` where a cast or nullability needs it), never `$N`. `TestQueriesUseNamedArgs` (`-short`) fails on a positional parameter in every `queries.sql` and in `testdata/queries/`.
- Select and insert named columns; `SELECT *` and an `INSERT` without a column list are not allowed.
- Call a generated query with the pool or transaction as the `db` argument: `sqlgen.New().GetDomain(ctx, db, id)`. A uuid column maps to `github.com/google/uuid.UUID`, except the typed columns ("Typed ids and names").
- `sqlc.yaml` sets `omit_unused_structs: true` (`models.go` of a store holds only the types its queries use) and `analyzer.database: false`, so generation needs no database.

Checks:

- `sqlc vet` checks the queries against a database with the migrations applied: `sqlc/db-prepare` (the query is valid). `TestVetQueriesNoSeqScan` reads the `queries.sql` of every `sqlc.yaml` entry through `sqlc generate` (JSON output), plans each query with `EXPLAIN (GENERIC_PLAN, FORMAT JSON)` and sequential scans turned off, and fails on a `Seq Scan` at any step of the plan (CTE, subquery, join). A CEL rule of `sqlc.yaml` cannot recurse, so there is none. A query that must scan a table takes the comment `/* @sqlc-vet-disable */`. A full index scan that only filters (no `Index Cond`) is not a `Seq Scan` and passes.
- The tests are in `internal/store/postgres/sql` and run with a database: in the `sql-check` job of the pull request gate, in the `test` job on a push to `v2`, and locally with `TEST_DATABASE_URL`. `TestTypedValuesFollowTheColumns` copies the first entry of `sqlc.yaml` with the real migrations and generates the queries of `testdata/queries` and of the domain store into a temp directory. `TestSeqScanDeepSteps` runs the check on `testdata/seqscan` (a scan in a CTE, a subquery and a deep join fails; an indexed deep plan and a disabled query pass). `TestVetQueries` vets every entry.
- To vet by hand, set `SQLC_VET_DATABASE_URL` to a migrated database and run `go tool sqlc vet -f sqlc.yaml`.
- `tools/dbschema` follows CREATE TABLE, DROP TABLE and ALTER TABLE (ADD, DROP and RENAME COLUMN, RENAME TO). Another statement form leaves the constants wrong; `tools/dbschema` `TestMatchesDatabase` compares them with the database and fails then.

`internal/store/postgres/sql/doc.go` holds the `go:generate` line. Run `go generate ./...` after a change to a `queries.sql` and commit its `internal/sqlgen`; `generate-diff` fails on a difference.

## Typed ids and names

An id or a name that finds or refers to another row has its own Go type per entity, in the database code too: a value of another kind, a `uuid.UUID` or a `string` variable does not compile where it is not expected.

| Value | Type | Rule |
|---|---|---|
| Id | `entity.ID[K]` (`DomainID`, `UserID`), `entity.FieldID[F]` | Reads with `Scan` and writes as a bind argument. A NULL read into one is an error (`entity.ErrNullID`): read a nullable column into `*DomainID`. No `Value`: `domain` does not import `database/sql/driver` |
| Name | A string type with `KeyName` per entity (`entity.DomainName`) | Make it from a string only with `entity.Parse<Name>`, which checks the format (`ParseDomainName`: 1 to 64 characters, valid UTF-8, no NUL, the size of `domains.name`). A constant (a string literal or a `const`) converts directly. A value read from the database is not checked again. An API input takes it as a `string` and its conversion code calls `Parse<Name>` (`api/AGENTS.md`, Input validation). the `bai` analyzer `nameconversion` rejects any other conversion |
| Mixed kinds (permission graph, `rbacstore.Gate`, the scope list of `search`) | `entity.RuntimeID` | Convert with `entity.As[K]` where one kind is expected |

- `sqlc.yaml` types the columns with `column:` overrides in the settings shared by every entry: the id of a domain and of a user, the columns that refer to them by a foreign key, the domain name and the columns that refer to it. A nullable column has `pointer: true`. The same overrides give T of `schema.Col[T]`, so the sqlc type and the search type of a column come from one list.
- `go test -short ./tools/dbschema` fails when a foreign key to a typed id or name has no override or the wrong `pointer`. For a new entity type, add its id and name columns to `typedRoots` in that test and the overrides to `sqlc.yaml`. A column that holds the id or name without a foreign key gets an override when a query uses it.
- An array argument: sqlc generates `[]uuid.UUID` for `ANY(@ids::uuid[])`. Keep the cast; without it sqlc generates the type of one element. A store method takes `[]DomainID` and converts it at the sqlc call.
- `TestTypedValuesFollowTheColumns` (`store/postgres/sql`) builds code with a wrong type and checks that the compiler rejects it.

## Search frame

`store/postgres/search` builds every admin search, scoped search and aggregate. A store builds `search.New[T](spec, scan)` once in its constructor (the scan function calls `Row.Scan` once) and calls `Admin(ctx, db, q)` or `Scoped(ctx, db, scopes, q)` (separate methods, one per store method) with a `Query`.

| Part | Rule |
|---|---|
| `Spec` | One per entity: `NewSpec(schema.<Table>, WithEntity, WithID, WithCreatedAt, ...)`. `WithScope(type, column)` maps a scope type to its column, `WithJoin(Join{Local, Remote})` adds a to-one relation an order may reach (`Remote` is a column of the joined table), `WithExclude` sets the condition every search applies (the exclusion of deleted rows), `WithMaxLimit` sets the page limit (default 100). Build it in the store constructor, not in a package variable |
| `Cond` | `Eq`, `IsNull`, `Match`, `Time`, `And`, `Or`, `Not`, `Exists`. A column is a `schema.Col[T]` and a value is a `T` and a bind argument: `Eq(schema.DomainsID, id)` takes a `DomainID`, not a `UserID` or a `uuid.UUID`. `Match` takes a column of a string type and `Time` a `time.Time` column with a `query.TimeFilter` (`After` and `Before` are exclusive). `Exists(join, where)` takes the column of the child table that equals the row id. The zero `Cond` is no condition and `And` drops it. `Eq` of nil, `Match` of an empty filter, `Or` or `Not` with an empty condition, and `Exists` inside `Exists` are `errcode.InvalidInput`. `Exists` is one level deep |
| Table of a column | A column of another table than the one it names is `search.ErrForeignColumn` before the query runs: in a condition (the Spec table, inside `Exists` the child table), in an order (a table the Spec does not join), in `Query.Columns` and in `WithID`, `WithCreatedAt`, `WithScope` and `Join.Local` (`NewSpec`) |
| Scope | `Scoped` takes the scope list. An empty list and a scope type without `WithScope` are errors; admin reads use `Admin` |
| Page | `Limit` and `Offset` only; no cursor. No argument gives `query.DefaultLimit`; a limit over `WithMaxLimit` and a negative limit or offset are `errcode.InvalidInput`. An entity that needs a cursor gets a separate `AdminCursorSearch` and `ScopedCursorSearch` next to `Admin` and `Scoped` (BEP-1086 `operations.md`); none exists yet |
| Total | `Result.Total` counts the rows of the scope and the condition, not the page. It comes in the same statement as the rows; an empty page reads it with one more query |
| Order | Map each order field of the entity to a `Ref` (`search.Col(schema.DomainsName)`) in a `search.OrderMap[F]` and turn the request with `search.Resolve`. No order gives `created_at DESC`. The frame adds the id as the last key in the direction of the last order key. An empty list, an unknown field and a field given twice are `errcode.InvalidInput` |
| Order column | Index it as `(column, id)`. Map a nullable column with `search.NullableCol(column)`: the order is `NULLS LAST` in both directions and the id key breaks the ties, so index a nullable column as `(column NULLS LAST, id)` and `(column DESC NULLS LAST, id DESC)`. A nested order reaches the column of a `WithJoin` table (LEFT JOIN on a unique remote column, one level) |

Tests: use `dbtest.New` with tables created in the test. Call `searchtest.CheckOrderIndexes(t, pool, spec, orderMap)` in the test of an entity store: it fails when the first page of an order by any field, in both directions, has a `Seq Scan` with sequential scans turned off.

## Permission graph and gate

The graph rows have the shape the Python write ops write (`graph_write.py`, `entity_write.py` under `ai.backend.manager.repositories.ops.v2`). The tests in `store/postgres/graph` state the expected rows per function.

| Function | Python | Rows |
|---|---|---|
| `Writer.ProvisionGlobal(ctx, tx, id)` | `_provision` | node (`virtual_entities`), self own (`entity_memberships`, not capped), self govern (`scope_bindings`, no cap). No-op when the node exists |
| `Writer.ProvisionIn(ctx, tx, id, createdIn)` | `_provision`, `_created_in` | the above, and each scope owns (not capped, cap rows removed) and governs the entity. A scope without a node is errcode NotFound |
| `Writer.ProvisionPresetRoles(ctx, tx, id, t)` | `_create_preset_roles` | a `roles` row per active preset of the entity type (`system`, `active`), the role provisioned and created in the entity, `permissions` rows (bit 0 skipped). Call it after `ProvisionGlobal` or `ProvisionIn` |
| `Writer.Teardown(ctx, tx, id)` | `_teardown` | the node (relations go by foreign key), the labels, and the nodes of the roles and shares the cascade takes. No-op without a node |

- `graph.New()` builds the `Writer` once (it holds the sqlc `Queries`). An entity store calls its methods in its own transaction and passes the `pgx.Tx`. A create calls `ProvisionIn`, then `ProvisionPresetRoles` for a role-managed entity; a purge calls `Teardown`.
- `graph` calls the sqlc queries of `graph/queries.sql` (`graph/internal/sqlgen`) with the transaction.
- A role name template accepts `{{ scope.id }}`, `{{ scope.name }}` and `{{ scope.type }}`. Another expression, or an empty result, gives the fallback name `<type>-<id[:8]>-role` (Python falls back the same way on a template it cannot render).
- `rbacstore.Gate` (`store/postgres/rbac`) has one method per operation shape. `Single`, `Bulk`, `Scope` and `Relation` take the transaction (`Single(ctx, tx, op, id)`, `Bulk(ctx, tx, op, ids)`, `Scope(ctx, tx, op, scopes)`, `Relation(ctx, tx, op, Pair)`); `Global` and `Public` take `(ctx, op)`. An entity store method calls it first, in its transaction. A principal other than a superadmin is errcode Forbidden (`Bulk` returns an `rbac.BulkDecision`, with the ids in `Denied` and no error; both lists keep the input order and a repeated id keeps each position), a context without a principal is Unauthorized. The `PermissionReader` reads with the same transaction and is not called yet; own and govern decisions join `Gate.allowedIDs` (the `Bulk` set) and `decide` without changing the signatures.
- `audit.Recorder.Record(ctx, tx, entry)` (`store/postgres/audit`) takes an `audit.Entry` (the `rbac.Operation`, the target ids, the result, the error) and writes in the transaction of the operation.

## Domain store and request history

- `store/postgres/service/domain` (`domainstore`) is the first entity store. One method is one transaction with the gate, the audit entry and the body; there is no service layer. The body and the gate run in a savepoint, so a rejected or failed operation writes nothing, and its audit entry (`Refused`, `Failed`) still commits with the outer transaction. An audit write that fails aborts the operation.
- Soft delete, restore and purge change `desired_state` only and write a `request` row to `transition_history` through `store/postgres/history`. A request that finds the row already in the asked state returns it and writes no row. The `state` transition and the purge cleanup belong to the worker.
- A partial bulk operation calls `Gate.Bulk` once, then runs each permitted item in its own savepoint with its own audit entry. A failed item is in `Failed` and does not undo the others. The id list is checked (1 to `domain.MaxBulkItems`, no repeat) before the transaction.
- `transition_history` is partitioned by month on `created_at`. The migration creates the partitions of 2026-01 to 2028-12; a row outside them is rejected.
