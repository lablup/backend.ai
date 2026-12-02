# Go server layers

The manager and the worker are built from the layers below. A request flows from the top layer to the bottom one, and every layer exchanges `domain` types. The import rules are enforced by golangci-lint `depguard` (`.golangci.yml`); a test file is outside them.

## Layers

| Layer | Packages (under `internal/`) | Does | Does not | Defines |
|---|---|---|---|---|
| HTTP | `manager/app` (`routes.go` registers the REST tags and the GraphQL endpoint under `/api`), `api/middleware` | listen, request id, log, panic recovery, authentication that puts `rbac.Principal` in the context | decide an operation | none |
| api | `api/rest/<tag>`, `api/graphql/resolver`, `api/compat`, `api/pageinput`, `api/rest/problem` | convert generated types and `domain` types, convert page arguments, map `errcode` to a response | check permission, write SQL, hold a business rule | the Service interface it calls |
| service | `service/<entity>`, `service/rbac` (`rbacsvc`), `service/audit` | gate, guard, audit record, intent record request | write SQL, open a transaction, use HTTP | the Store interface it calls |
| store | `store/postgres`, `store/postgres/service/<entity>`, `search`, `graph`, `rbac` (`rbacstore`), `schema`, `sql/gen` | transaction, query, permission graph write, error translation | hold a business rule, check permission | none |
| domain | `domain/entity`, `domain/<entity>`, `domain/rbac`, `query`, `patch`, `errcode` | the types every layer uses | behave | none |

- Only the `app` packages and the reconcile and runtime base packages import `internal/routine`; `depguard` denies it in the other layers.
- The package name of an entity subpackage carries the layer suffix (`domainsvc`, `domainstore`, `domainsrest`, `domainasm`), so it does not collide with the `domain` type package.
- `api/rest/<tag>/gen`, `api/graphql/gen`, `store/postgres/sql/gen` and `store/postgres/schema` are generated. Do not edit them. How the SQL ones are generated is in "Store generation" below. How the API code is generated and registered is in `api/AGENTS.md`.
- `api/frametest` is the test entity of the API frame. Do not import it outside test files.

## Assembly

| Package | Role | May import |
|---|---|---|
| `cmd/<binary>` | `main` only. Calls `app.Main` | `internal/<binary>/app` |
| `internal/<binary>/app` | Options → Complete → New, Start, Stop, Main | implementations, `assembly`, the generated GraphQL executor |
| `internal/assembly/<entity>` | builds store → service → REST handler of an entity | `domain`, `service`, `api`, `store/postgres` |
| `internal/routine` | `Group`: starts every goroutine with a context, joins them, turns a panic into an error | standard library |

- Read every setting into `Options`, check it in `Options.Complete`, and pass the completed value down as an argument. A layer package takes only its own `Options` or `Config`.
- Use no DI library, no `init()` registration and no global service. `go run ./tools/codecheck` enforces the last two.
- A new layer package gets a `doc.go` with its contract. Do not change a `depguard` rule to make an import pass; move the type or the code.
- A test of a package with a database uses `dbtest.New` and is skipped under `-short`.

## Store generation

| Source | Generated | Command | Rule |
|---|---|---|---|
| `migrations/*.sql` | `store/postgres/schema/tables.go` | `go generate ./...` runs `tools/dbschema`, which reads the Up sections of the migrations without a database | `Table` and `Column` constants only: a table is `Domains`, a column is `<Table><Column>` (`DomainsName`) holding the bare column name. A new table or column appears with its migration |
| `sqlc.yaml`, `store/postgres/sql/queries/*.sql` | `store/postgres/sql/gen` (package `sqlgen`) | `go tool sqlc generate -f sqlc.yaml` (sqlc is pinned by the `tool` directive in `go.mod`) | `go generate ./...` must leave no difference; `generate-diff` checks it |

Query rules:

- A query file is `queries/<entity>_service.sql` (the service store) or `queries/<entity>_reconcile.sql` (the reconcile store).
- A query name is the store method name: `Create<Entity>`, `Get<Entity>`, `Lookup<Entity>` (by natural key), `Update<Entity>` (user-editable fields only, never intent or status), `SoftDelete<Entity>`, `Restore<Entity>`, `Purge<Entity>`. `SoftDelete`, `Restore` and `Purge` set only fixed values (for example `intent` active to deleted) and put the allowed transition in the WHERE clause. Write no other lookup. The permission graph file `queries/graph.sql` is the exception: its names are `<Verb><Row>` with the verbs `Insert`, `Upsert`, `Select` and `Delete` on the graph rows (`InsertGraphNode`, `UpsertScopeMemberships`).
- Admin search, scoped search and aggregate are not sqlc queries; the search frame (`store/postgres/search`) builds them.
- Write parameters as named arguments (`@name`, or `sqlc.arg(name)` and `sqlc.narg(name)` where a cast or nullability needs it), never `$N`. `TestQueriesUseNamedArgs` (`-short`) fails on a positional parameter in `queries/` and `testdata/queries/`.
- Select and insert named columns; `SELECT *` and an `INSERT` without a column list are not allowed.
- Call a generated query with the pool or transaction as the `db` argument: `sqlgen.New().GetDomain(ctx, db, id)`. A uuid column maps to `github.com/google/uuid.UUID`.
- `sqlc.yaml` sets `omit_unused_structs: true` (`gen/models.go` holds only the types the queries use) and `analyzer.database: false`, so generation needs no database.

Checks:

- `sqlc vet` checks the queries against a database with the migrations applied: `sqlc/db-prepare` (the query is valid) and the EXPLAIN rule `no-seq-scan` in `sqlc.yaml` (the plan has no `Seq Scan`). A query that must scan a table takes the comment `/* @sqlc-vet-disable */`.
- The tests are in `internal/store/postgres/sql` and run where the database tests run: on a push to `v2` and locally with `TEST_DATABASE_URL`, not in the pull request gate. `TestFrame` copies `sqlc.yaml` with the real migrations, generates a query of `testdata/queries` into a temp directory and vets it. `TestFrameVetRejectsSeqScan` checks that the rule fails a scan. `TestVetQueries` vets `queries/`.
- To vet by hand, set `SQLC_VET_DATABASE_URL` to a migrated database and run `go tool sqlc vet -f sqlc.yaml`.
- `tools/dbschema` follows CREATE TABLE, DROP TABLE and ALTER TABLE (ADD, DROP and RENAME COLUMN, RENAME TO). Another statement form leaves the constants wrong; `tools/dbschema` `TestMatchesDatabase` compares them with the database and fails then.

`internal/store/postgres/sql/doc.go` holds the `go:generate` line. Run `go generate ./...` after a change to `queries/` and commit `sql/gen`; `generate-diff` fails on a difference.

## Search frame

`store/postgres/search` builds every admin search, scoped search and aggregate. A store builds `search.New[T](spec, scan)` once in its constructor (the scan function calls `Row.Scan` once) and calls `Admin(ctx, db, q)` or `Scoped(ctx, db, scopes, q)` (separate methods, one per store method) with a `Query`.

| Part | Rule |
|---|---|
| `Spec` | One per entity: `NewSpec(schema.<Table>, WithEntity, WithID, WithCreatedAt, ...)`. `WithScope(type, column)` maps a scope type to its column, `WithJoin` adds a to-one relation an order may reach, `WithExclude` sets the condition every search applies (the exclusion of deleted rows), `WithMaxLimit` sets the page limit (default 100). Build it in the store constructor, not in a package variable |
| `Cond` | `Eq`, `IsNull`, `Match`, `And`, `Or`, `Not`, `Exists`. A column is a `schema.Column`, a value is a bind argument. The zero `Cond` is no condition and `And` drops it. `Eq` of nil, `Match` of an empty filter, `Or` or `Not` with an empty condition, and `Exists` inside `Exists` are `errcode.InvalidInput`. `Exists` is one level deep |
| Scope | `Scoped` takes the scope list. An empty list and a scope type without `WithScope` are errors; admin reads use `Admin` |
| Page | `Limit` and `Offset` only; no cursor. No argument gives `query.DefaultLimit`; a limit over `WithMaxLimit` and a negative limit or offset are `errcode.InvalidInput`. An entity that needs a cursor gets a separate `AdminCursorSearch` and `ScopedCursorSearch` next to `Admin` and `Scoped` (BEP-1086 `operations.md`); none exists yet |
| Total | `Result.Total` counts the rows of the scope and the condition, not the page. It comes in the same statement as the rows; an empty page reads it with one more query |
| Order | Map each order field of the entity to a `Ref` in a `search.OrderMap[F]` and turn the request with `search.Resolve`. No order gives `created_at DESC`. The frame adds the id as the last key in the direction of the last order key. An empty list, an unknown field and a field given twice are `errcode.InvalidInput` |
| Order column | Index it as `(column, id)`. Map a nullable column with `search.NullableCol`: the order is `NULLS LAST` in both directions and the id key breaks the ties, so index a nullable column as `(column NULLS LAST, id)` and `(column DESC NULLS LAST, id DESC)`. A nested order reaches the column of a `WithJoin` table (LEFT JOIN on a unique remote column, one level) |

Tests: use `dbtest.New` with tables created in the test. Call `searchtest.CheckOrderIndexes(t, pool, spec, orderMap)` in the test of an entity store: it fails when the first page of an order by any field, in both directions, has a `Seq Scan` with sequential scans turned off.

## Permission graph and gate

The graph rows have the shape the Python write ops write (`graph_write.py`, `entity_write.py` under `ai.backend.manager.repositories.ops.v2`). The tests in `store/postgres/graph` state the expected rows per function.

| Function | Python | Rows |
|---|---|---|
| `graph.ProvisionGlobal(ctx, tx, id)` | `_provision` | node (`virtual_entities`), self own (`entity_memberships`, not capped), self govern (`scope_bindings`, no cap). No-op when the node exists |
| `graph.ProvisionIn(ctx, tx, id, createdIn)` | `_provision`, `_created_in` | the above, and each scope owns (not capped, cap rows removed) and governs the entity. A scope without a node is errcode NotFound |
| `graph.ProvisionPresetRoles(ctx, tx, id, t)` | `_create_preset_roles` | a `roles` row per active preset of the entity type (`system`, `active`), the role provisioned and created in the entity, `permissions` rows (bit 0 skipped). Call it after `ProvisionGlobal` or `ProvisionIn` |
| `graph.Teardown(ctx, tx, id)` | `_teardown` | the node (relations go by foreign key), the labels, and the nodes of the roles and shares the cascade takes. No-op without a node |

- An entity store calls these in its own transaction and passes the `pgx.Tx`. A create calls `ProvisionIn`, then `ProvisionPresetRoles` for a role-managed entity; a purge calls `Teardown`.
- `graph` calls the sqlc queries of `queries/graph.sql` (`sql/gen`) with the transaction.
- A role name template accepts `{{ scope.id }}`, `{{ scope.name }}` and `{{ scope.type }}`. Another expression, or an empty result, gives the fallback name `<type>-<id[:8]>-role` (Python falls back the same way on a template it cannot render).
- `rbacsvc.Gate` has one method per operation shape (`Single`, `Bulk`, `Scope`, `Relation`, `Global`, `Public`); a service method calls it first. A principal other than a superadmin is errcode Forbidden (`Bulk` returns an `rbac.BulkDecision`, with the ids in `Denied` and no error; both lists keep the input order and a repeated id keeps each position), a context without a principal is Unauthorized. The `PermissionReader` is not read yet; own and govern decisions join `Gate.allowedIDs` (the `Bulk` set) and `decide` without changing the signatures.
- `audit.Recorder.Record` takes an `audit.Entry` (the `rbac.Operation`, the target ids, the result, the error).
