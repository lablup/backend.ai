# Go server layers

The manager and the worker are built from the layers below (BEP-1107). Layers exchange `domain` types.

- The layer of a package is its box in the code structure figures (`docs/architecture/AGENTS.md`).
- Module imports follow the solid lines of the figures (`layerimport`).
- `depguard` limits external libraries and some module imports.
- The rules apply to test files too. What a test may also import is in `tools/lint/rules/layerimport.go`.

## Layers

Figures: [API server](../docs/architecture/code/api-server.svg), [worker](../docs/architecture/code/worker.svg).
The packages of a box are in the `code/<name>.yaml` of the same name.

| Layer | Does | Figure |
|---|---|---|
| Assembly | Creates implementations, passes them into ports, starts and stops the server | [assembly](../docs/architecture/code/assembly.svg) |
| Entry | Receives a request, a lease or a wake-up and calls an operation | [entry](../docs/architecture/code/entry.svg) |
| Operation | Defines one operation and its ports | [operation](../docs/architecture/code/operation.svg) |
| Implementation | Implements the ports | [implementation](../docs/architecture/code/implementation.svg) |
| Shared | Types, contracts and utilities of several layers | [shared](../docs/architecture/code/shared.svg) |
| Test tools | Test helpers. No import limit | [test tools](../docs/architecture/code/test-tools.svg) |
| Storage Proxy | Its layers follow BEP-1100 | [Storage Proxy](../docs/architecture/code/storage-proxy.svg) |

## Dependencies

- `worker/` imports no store or DB driver, except `worker/app` and the deprecated `historyimport`.
- Packages of different entities do not import each other: `domain`, the stores, `worker/machines`.
- Shared packages are exempt; `.golangci.yml` lists them in `siblingimport` `shared`.

## Plugins

- `authplugin` (BEP-1101) and `datasourceplugin` (BEP-1097) hold plugin contracts and plugins outside the core.
- Their rules are in each `doc.go`.
- A plugin imports no store, DB driver or global.
- A login method plugin imports no api or entity package either.
- A login method plugin opens no connection and reads no clock outside `Env`.

## Other rules

- A service layer is only for a synchronous outside call or a signature with a server key.
- What each service does is in its `doc.go`.
- `service/<entity>` imports only `domain` and the call library; it uses the DB through its own store interface.
- The entity's store implements that interface and `manager/app` connects them.
- An entity subpackage name carries the layer suffix (`domainstore`, `domainsrest`).
- Do not edit generated files: `api/storageproxy/gen`, `api/rest/<tag>/gen`, `api/graphql/gen`.
- Do not edit generated files: `store/**/internal/sqlgen`, `store/common/schema`.
- How they are generated: `store/common/sql/AGENTS.md`, [`../api/AGENTS.md`](../api/AGENTS.md).

## Package guides

Read the `AGENTS.md` of a package before you work in it. The contract of `routine` is in `routine/doc.go`.

| Package | Content |
|---|---|
| `store/AGENTS.md` | Store layout guardrails and the index of the store guides |
| `api/AGENTS.md` | `internal/api` |
| `manager/AGENTS.md` | API server assembly |
| `worker/AGENTS.md` | Machines and worker packages |
| `kernelentrypoint/AGENTS.md` | Kernel entrypoint |
| `storageproxy/AGENTS.md` | Storage Proxy |
| `clients/AGENTS.md` | Clients of outside systems and their import rules |
| `reconcile/AGENTS.md` | Attaching an entity to reconcile, changing its contract |
| `domain/AGENTS.md` | Where the kind and ID type of an entity live |
| `domain/rbac/AGENTS.md` | `rbac.Operation.ActionName` |
| `domain/requestctx/AGENTS.md` | Request id and client address in the context |
| `domain/entityext/AGENTS.md` | Entity extensions (BEP-1096) and `domain/secret` |

## Assembly

- `cmd/<binary>` holds only a `main` that calls `app.Main`, and imports only `internal/<binary>/app`.
- `internal/<binary>/app` goes Options, Complete, New, Start, Stop, Main.
- Read every setting into `Options`, check it in `Options.Complete` and pass it down as an argument.
- A layer package takes only its own `Options` or `Config`.
- Build shared dependencies once in `app` and inject them with a `Deps` struct.
- Those are the pool, `rbacstore.Gate`, `audit.Recorder` and `graph.Writer`.
- A store builds its own objects (sqlc `Queries`, searcher, `search.Spec`) in its constructor.
- No method constructs an object.
- Use no DI library, `init()` registration or global service.
- A new layer package writes its contract in `doc.go`.
- Do not change a `depguard` rule to make an import pass; move the type or the code.

## Tests with a database

- A DB test uses `dbtest.New` (`ReadOnly` if it writes nothing) and is skipped under `-short` (`/test-guide`).
- Add a tracer to a `dbtest.New` pool with `dbtest.Trace`; do not replace its tracer.
- After changing SQL, a table constant or a migration, run `go generate ./tools/dbuses`.
- Run it also after changing the code or a module version that `tools/dbtemplate` is built from.

## Typed ids and names

An id or name that finds or refers to another row has a Go type per entity, in database code too.

| Value | Type |
|---|---|
| Id | `entity.ID[K]` (`DomainID`), `entity.FieldID[F]`. NULL is an error: read a nullable column into `*ID` |
| Name | A string type with `KeyName` per entity (`entity.DomainName`) |
| Mixed kinds | `entity.RuntimeID`. Convert with `entity.As[K]` where one kind is expected |

- Make a name only with the `Parse<Name>` of its package or from a constant (`nameconversion`).
- An API input takes a name as `string`; its conversion code calls `Parse<Name>` ([`../api/AGENTS.md`](../api/AGENTS.md)).
- A new entity puts its kind and ID type in `domain/entity/<entity>` (`domain/AGENTS.md`).
- The `sqlc.yaml` overrides that type the columns are in `store/common/sql/AGENTS.md`.
