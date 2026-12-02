<!-- context-for-ai
type: detail-doc
parent: BEP-1085 (v2 Go Code Structure)
scope: DB query packages of the api and the worker, transaction ownership of the store, enforcement and checks, gqlgen and oapi-codegen, schema sources
depends-on: [layers.md]
-->

# BEP-1085: DB Access and API Generation

## Design

### Query methods and store packages

![Query methods and store packages](db-access.svg)

The store owns the transaction, and queries are written in two methods: the dynamic reads of the api and fixed queries. Store packages are split by the name of the layer that uses them, and the state model and deletion lifetime follow BEP-1084.

| Query | Writing method |
|---|---|
| api reads (dynamic: filter, sort, page, selected fields) | Must go through the dynamic query frame `internal/store/postgres/search/`. The frame prevents a missing scope and a query without a page cap |
| Fixed queries (intent record of the api, claim `FOR UPDATE SKIP LOCKED` of the worker, conditional transition by `term`, batch deletion) | Static SQL in `internal/store/postgres/sql/queries/*.sql`, generated into `sql/gen/` by sqlc |

| store package | Layer that uses it | Uses |
|---|---|---|
| `internal/store/postgres/service/<entity>/` | service | search and sql |
| `internal/store/postgres/reconcile/<entity>/` | reconcile | sql only |
| `internal/store/postgres/schema/` | both | Shares the table types generated from the migrations |

Rejected alternative: write everything with one query builder. The dynamic queries of the api and the optimized queries of the worker have different review standards and checks, so one method cannot enforce both.

### Enforcement and checks

![Dependency enforcement and CI checks of the store](db-enforce.svg)

depguard enforces the boundary between the two methods, and sqlc vet in CI applies rules (no sequential scan of a large table and so on) to the EXPLAIN result on a test DB. Review checks static SQL file by file with its execution plan, and checks that an api query went through the search frame.

| Enforcement | Content |
|---|---|
| depguard | The reconcile store and `internal/reconcile` do not import search or a query builder |
| depguard | The service store and the reconcile store do not import each other |
| depguard | `service` and `reconcile` do not import the DB driver or SQL packages directly |
| depguard | The api binary assembly uses only the service store and the worker assembly only the reconcile store |
| CI | sqlc vet applies rules to the EXPLAIN result on a test DB |
| Review | Static SQL with its execution plan, api queries for going through the search frame |

| Item | Rule |
|---|---|
| Query rules | No `SELECT *`, no `INSERT` without a column list and no `COPY` |
| Transaction | The store owns it |
| Connection | A connection pool cap per server, without PgBouncer |
| Name uniqueness | Applies only to rows that are not deleted |

### API code generation and schema sources

![API code generation and schema sources](api-generation.svg)

The schema source is decided first and generated code goes in `gen/` packages. The hand-written code is the handlers and resolvers that implement the generated server interface. The operation API lives under `/api`, and the contract that serves GQL and REST v2 with the same DTO follows BEP-1084.

| Target | Rule |
|---|---|
| GQL schema source | `api/graphql/<entity>.graphqls` (each file has `extend type Query` and `extend type Mutation`), `api/graphql/common.graphqls` (scalars, common enums, page) |
| GQL generation | `internal/api/graphql/gen/`. The gqlgen exec and resolver layout is follow-schema, one generated file per schema file |
| GQL resolver | Hand-written `internal/api/graphql/resolver/<entity>.resolvers.go`. The root resolver composes the per-entity resolvers |
| REST schema source | `api/openapi/<tag>.yaml`, common parts in `api/openapi/components/*.yaml` |
| REST generation | `internal/api/rest/<tag>/gen/`. oapi-codegen generates per tag |
| REST handler | Hand-written `internal/api/rest/<tag>/handler.go`. Implements the generated server interface |
| `api/legacy/` | The Python snapshot and its per-entity split files. The snapshot is not edited and is the compatibility check baseline. The schema PR of an entity deletes that entity's split files. The check compares the schema merged from the new schema and the remaining split files with the snapshot |

| Generated file | Rule |
|---|---|
| First line | `// Code generated ... DO NOT EDIT.` |
| PR view | Collapsed by linguist-generated in `.gitattributes` |
| CI | Check for no diff after `go generate` |
| Conflict | Regenerate after a rebase |
