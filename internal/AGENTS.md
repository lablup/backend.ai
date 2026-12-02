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
- `api/rest/<tag>/gen`, `api/graphql/gen`, `store/postgres/sql/gen` and `store/postgres/schema` are generated. Do not edit them. How the SQL ones are generated is in "Store generation" below; `sql/gen` appears with the first query. How the API code is generated and registered is in `api/AGENTS.md`.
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
- A query name is the store method name: `Create<Entity>`, `Get<Entity>`, `Lookup<Entity>` (by natural key), `Update<Entity>` (user-editable fields only, never intent or status), `SoftDelete<Entity>`, `Restore<Entity>`, `Purge<Entity>`. `SoftDelete`, `Restore` and `Purge` set only fixed values (for example `intent` active to deleted) and put the allowed transition in the WHERE clause. Write no other lookup.
- Admin search, scoped search and aggregate are not sqlc queries; the search frame (`store/postgres/search`) builds them.
- Select and insert named columns; `SELECT *` and an `INSERT` without a column list are not allowed.
- Call a generated query with the pool or transaction as the `db` argument: `sqlgen.New().GetDomain(ctx, db, id)`. A uuid column maps to `github.com/google/uuid.UUID`.
- `sqlc.yaml` sets `omit_unused_structs: true` (`gen/models.go` holds only the types the queries use) and `analyzer.database: false`, so generation needs no database.

Checks:

- `sqlc vet` checks the queries against a database with the migrations applied: `sqlc/db-prepare` (the query is valid) and the EXPLAIN rule `no-seq-scan` in `sqlc.yaml` (the plan has no `Seq Scan`). A query that must scan a table takes the comment `/* @sqlc-vet-disable */`.
- The tests are in `internal/store/postgres/sql` and run where the database tests run: on a push to `v2` and locally with `TEST_DATABASE_URL`, not in the pull request gate. `TestFrame` copies `sqlc.yaml` with the real migrations, generates a query of `testdata/queries` into a temp directory and vets it. `TestFrameVetRejectsSeqScan` checks that the rule fails a scan. `TestVetQueries` vets `queries/` and is skipped while it holds no query.
- To vet by hand, set `SQLC_VET_DATABASE_URL` to a migrated database and run `go tool sqlc vet -f sqlc.yaml`.
- `tools/dbschema` follows CREATE TABLE, DROP TABLE and ALTER TABLE (ADD, DROP and RENAME COLUMN, RENAME TO). Another statement form leaves the constants wrong; `tools/dbschema` `TestMatchesDatabase` compares them with the database and fails then.

There is no query yet, so `store/postgres/sql` has no `go:generate` line (sqlc fails on an empty query directory) and `sql/gen` does not exist. The first store PR (BAI-1703) enables it:

1. Add `queries/<entity>_service.sql` under `internal/store/postgres/sql/`.
2. Add `//go:generate go tool sqlc generate -f ../../../../sqlc.yaml` to `internal/store/postgres/sql/doc.go`.
3. Run `go generate ./...` and commit `sql/gen`.
