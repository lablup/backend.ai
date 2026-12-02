# Go server layers

The manager and the worker are built from the layers below. A request flows from the top layer to the bottom one, and every layer exchanges `domain` types. The import rules are enforced by golangci-lint `depguard` (`.golangci.yml`); a test file is outside them.

## Layers

| Layer | Packages (under `internal/`) | Does | Does not | Defines |
|---|---|---|---|---|
| HTTP | `manager/app`, `api/middleware` | listen, request id, log, panic recovery, authentication that puts `rbac.Principal` in the context | decide an operation | none |
| api | `api/rest/<tag>`, `api/graphql/resolver`, `api/compat`, `api/pageinput`, `api/rest/problem` | convert generated types and `domain` types, convert page arguments, map `errcode` to a response | check permission, write SQL, hold a business rule | the Service interface it calls |
| service | `service/<entity>`, `service/rbac` (`rbacsvc`), `service/audit` | gate, guard, audit record, intent record request | write SQL, open a transaction, use HTTP | the Store interface it calls |
| store | `store/postgres`, `store/postgres/service/<entity>`, `search`, `graph`, `rbac` (`rbacstore`), `schema`, `sql/gen` | transaction, query, permission graph write, error translation | hold a business rule, check permission | none |
| domain | `domain/entity`, `domain/<entity>`, `domain/rbac`, `query`, `patch`, `errcode` | the types every layer uses | behave | none |

- Only the `app` packages and the reconcile and runtime base packages import `internal/routine`; `depguard` denies it in the other layers.
- The package name of an entity subpackage carries the layer suffix (`domainsvc`, `domainstore`, `domainsrest`, `domainasm`), so it does not collide with the `domain` type package.
- `api/rest/<tag>/gen`, `api/graphql/gen`, `store/postgres/sql/gen` and `store/postgres/schema` are generated. Do not edit them.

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
