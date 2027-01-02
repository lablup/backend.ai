# Go server layers

The manager and the worker are built from the layers below (BEP-1107). Every layer exchanges `domain` types.
The layer of a package is its box in the code structure figures (`docs/architecture/AGENTS.md`).
Imports between the packages of this module follow the solid lines of the figures, and the `bai` analyzer `layerimport` checks them. golangci-lint `depguard` (`.golangci.yml`) limits the imports of external libraries, and some of its rules also limit imports between the packages of this module.

The rules apply to test files too, through `layerimport`. Most `depguard` rules skip test files; the ones that do not still apply. A test file may also import:

- a test tool package (`dbtest`, `api/frametest`, a directory ending in `test`, `example`); a test tool package has no import limit, its test files included
- for a test of a store of a server, the shared stores of that server (API server: `pipeline`, `search`, `standard`, `rbac`, `audit`, `writepos`; worker: `lease`, `listen`, `history`)
- for a test of an assembly package (`manager/app`, `manager/roleseed`, `worker/app`), every layer, the other server's store and `storageproxy/**` included; those of the API server (`manager/app`, `manager/roleseed`) import no runtime
- for the test of the deprecated `worker/historyimport`, anything: it checks the copy through the API server history store

## Layers

The 1 depth figures of the servers are [API server](../docs/architecture/code/api-server.svg) and [worker](../docs/architecture/code/worker.svg).
The packages of a box are listed in the `code/<name>.yaml` of the same name as the figure.

| Layer | Does | 2 depth figure |
|---|---|---|
| Assembly | creates implementations, passes them into ports, and starts and stops the server | [assembly](../docs/architecture/code/assembly.svg) |
| Entry | receives a request, a lease or a wake-up and calls an operation | [entry](../docs/architecture/code/entry.svg) |
| Operation | defines one operation and its ports | [operation](../docs/architecture/code/operation.svg) |
| Implementation | implements the ports | [implementation](../docs/architecture/code/implementation.svg) |
| Shared | types, contracts and utilities that several layers use | [shared](../docs/architecture/code/shared.svg) |
| Test tools | helpers that tests use; no import limit | [test tools](../docs/architecture/code/test-tools.svg) |
| Storage Proxy | its layers follow BEP-1100 | [Storage Proxy](../docs/architecture/code/storage-proxy.svg) |

The package rules (does, does not, defines) of `api`, `manager`, `worker`, `kernelentrypoint`, `storageproxy`, `reconcile`, `store` and `domain` are in the `AGENTS.md` of that directory, and those of `clients` are in `clients/AGENTS.md` ("Package guides" below).
The rules of `authplugin` and `datasourceplugin` are in "Plugins", those of `service` in "Other rules", and those of `routine` in "Other rules" and "Assembly".

### Plugins

- `authplugin` and `authplugin/*` are the contract of a login method plugin (BEP-1101) and the plugins, outside the server core (depguard `authplugin`).
  - They do not import a store, an api or entity package, the DB driver or a global, and do not open a connection or read the clock outside `Env`.
  - They define the interfaces a plugin implements.
  - The contract and the rules of each login method plugin are in the `doc.go` of its package. `authplugintest` holds the fake plugins and the contract tests every plugin runs.
  - The `Provider` of the `ldap`, `webhook`, `oidc` and `oauth2` kinds is declared in its plugin package; `manager/app` and `worker/app` both register it.
- `datasourceplugin`, `datasourceplugin/prometheus` and `datasourceplugin/victorialogs` are the contract of a data source plugin (BEP-1097) and its plugins.
  - They do not import a store, the DB driver or a global.
  - They define the interfaces a plugin implements, `Reader` and `Creator`.
  - depguard `datasourceplugin` checks `datasourceplugin`; its contract is in `datasourceplugin/doc.go`.

### Other rules

- The `worker/machines/<entity>` packages do not import each other (the `devflow` analyzer `siblingimport`). Each imports only `reconcile` and `domain` (depguard).
- Signing lives in `domain/storageproxy`, not in `service/`: the request and state signatures are pure functions of bytes, keys and time, and both the Manager worker and the Storage Proxy binaries import it.
- Only the `app` packages, the reconcile and runtime base packages, `worker/environment`, `worker/kubernetesenv` and `clients` import `internal/routine`.
- No package under `worker/` imports a store or the DB driver (depguard rule `worker`), except `worker/app` and the deprecated `worker/historyimport`.
- `worker/environment` and `worker/kubernetesenv` never import a store, a machine or the DB driver (`depguard` rules `worker-environment` and `worker-kubernetesenv` list what each may import).
- A service layer exists only for a synchronous call to an outside system or a signature with a key the server holds. What each `service/<entity>` does is in its `doc.go`.
- `service/<entity>` imports only `domain` and the library of the call, and reaches the database through a store interface it defines (`depguard` rule `service`).
- The store of the entity implements the interface and `manager/app` connects them.
- The package name of an entity subpackage carries the layer suffix (`domainstore`, `domainsrest`), so it does not collide with the `domain` type package.
- `api/storageproxy/gen`, `api/rest/<tag>/gen`, `api/graphql/gen`, `store/**/internal/sqlgen` and `store/common/schema` are generated. Do not edit them.
  - How the SQL ones are generated is in `store/common/sql/AGENTS.md`. How the API code is generated and registered is in [`../api/AGENTS.md`](../api/AGENTS.md).
- `api/frametest` is the test entity of the API frame. Do not import it outside test files.
- Packages of different entities under `domain/` do not import each other; the `devflow` analyzer `siblingimport` checks it. The same rule for the stores is in `store/AGENTS.md`.
  - The shared packages are exempt: `entity`, `query`, `patch`, `errcode`, `rbac`, `lifecycle`, `worker`, `entityext`, `resourceopts`, `metricsendpoint`, `export`, `metric`, `logquery`, `container`, `replicagroup`, `sessionvalues`.

## Package guides

Read the `AGENTS.md` of a package before you work in it.

| Package | Content |
|---|---|
| `store/AGENTS.md` | Store layout guardrails and the index of the store package guides (store generation and query rules: `store/common/sql/AGENTS.md`) |
| `api/AGENTS.md` | The package rules of `internal/api` |
| `manager/AGENTS.md` | The rules of the API server assembly |
| `worker/AGENTS.md` | The rules of the Machines and the worker packages |
| `kernelentrypoint/AGENTS.md` | The rules of the kernel entrypoint |
| `storageproxy/AGENTS.md` | The rules of the Storage Proxy |
| `clients/AGENTS.md` | What a client of an outside system does and its import rules (BEP-1107) |
| `reconcile/AGENTS.md` | How to attach an entity to the reconcile layer and how to change its contract |
| `domain/AGENTS.md` | Where the kind and the ID type of an entity live (`domain/entity`, `domain/entity/<entity>`) |
| `domain/rbac/AGENTS.md` | `rbac.Operation.ActionName` |
| `domain/requestctx/AGENTS.md` | The request id and the client address in the context |
| `domain/entityext/AGENTS.md` | Entity extensions of an entity kind (BEP-1096): `settings`, the registry, the enabled state, query keys, and `domain/secret` |

## Assembly

- `cmd/<binary>` holds only `main`, which calls `app.Main`. It imports only `internal/<binary>/app`.
- `internal/<binary>/app` goes Options → Complete → New, Start, Stop, Main.
- Start every goroutine with the `Group` of `internal/routine`. `Group` starts it with a context, joins it and turns a panic into an error.
- Read every setting into `Options`, check it in `Options.Complete`, and pass the completed value down as an argument. A layer package takes only its own `Options` or `Config`.
- Construction: shared dependencies (the pool, `rbacstore.Gate`, `audit.Recorder`, `graph.Writer`) are built once in `app` and injected through a `Deps` struct.
  - A store builds its own objects (sqlc `Queries`, a searcher, a `search.Spec`) in its constructor. No method constructs an object.
- Use no DI library, no `init()` registration and no global service. `go tool lint run` enforces the last two.
- A new layer package gets a `doc.go` with its contract. Do not change a `depguard` rule to make an import pass; move the type or the code.
- A test of a package with a database uses `dbtest.New`, or `dbtest.ReadOnly` for a check that writes nothing and reads query plans, and is skipped under `-short`.
- `dbtest.New` and `dbtest.ReadOnly` hold the rows of `dbtest/seed/minimum` only. A test makes any other row it reads.
- A test that passes fails on cleanup when it accessed a table of a `dbtest.New` database that its package does not register. `go generate ./tools/dbuses` registers a table the code names.
- A table the SQL of a test names fails even when a foreign key links it to a registered one.
- A test that traces a pool of `dbtest.New` keeps the tracer it has (`dbtest.Trace`).
- A package whose tests call `dbtest.New` or `dbtest.ReadOnly` commits the `uses_gen_test.go` that `go generate ./tools/dbuses` writes; a `TestMain` of the package calls `useTables()`.
- `go generate ./tools/dbuses` fails unless `tools/dbuses/allow.go` lists exactly the packages that register the whole schema, each with all its reasons. The error names the code.
- A package whose test binary holds code that reads a file registers the whole schema. Keep such code in a package a store test does not import.
- Spell the table names in a new test so its package registers tables. Add an entry to the list only when that is not possible.
- The tool reads a name appended to SQL from a literal, a schema constant, or an element, key or field of a composite literal of the same declaration.
- It does not read a parameter, a call or a variable a method is called on (a method of its field included), nor a slice or map held inside another literal or used other than to read it. Pick the whole query from a map literal there.
- Run `go generate ./tools/dbuses` after you change SQL, a table constant, a migration, the code `tools/dbtemplate` is built from or the version of a module it uses.
- A test of the migrations, and a test outside `internal/store` that runs the product on an installed database, uses `dbtest/migrationtest` (`New`, `NewFrom`, `NewSeeded`).

## Typed ids and names

An id or a name that finds or refers to another row has its own Go type per entity, in the database code too: a value of another kind, a `uuid.UUID` or a `string` variable does not compile where it is not expected.

| Value | Type | Rule |
|---|---|---|
| Id | `entity.ID[K]` (`DomainID`, `UserID`), `entity.FieldID[F]` | Reads with `Scan` and writes as a bind argument. A NULL read into one is an error (`entity.ErrNullID`): read a nullable column into `*DomainID`. No `Value`: `domain` does not import `database/sql/driver` |
| Name | A string type with `KeyName` per entity (`entity.DomainName`) | Made from a string only as below |
| Mixed kinds (permission graph, `rbacstore.Gate`, the scope list of `search`) | `entity.RuntimeID` | Convert with `entity.As[K]` where one kind is expected |

Names:

- Make a name from a string only with the `Parse<Name>` of the package that declares it (`entity.Parse<Name>`, or `Parse<Name>` of `entity/<entity>`), which checks the format.
  - `ParseDomainName`: 1 to 64 characters, valid UTF-8, no NUL, the size of `domains.name`.
- A constant (a string literal or a `const`) converts directly. The `bai` analyzer `nameconversion` rejects any other conversion.
- A value read from the database is not checked again.
- An API input takes a name as a `string` and its conversion code calls `Parse<Name>` ([`../api/AGENTS.md`](../api/AGENTS.md), Input validation).

The `sqlc.yaml` overrides that type the columns are in `store/common/sql/AGENTS.md`. A new entity puts its kind and ID type in `domain/entity/<entity>` (`domain/AGENTS.md`).
