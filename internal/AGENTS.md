# Go server layers

The manager and the worker are built from the layers below. A request flows from the top layer to the bottom one (api, store, domain), and every layer exchanges `domain` types. The import rules are enforced by golangci-lint `depguard` (`.golangci.yml`).
The `bai` analyzer `layerimport` also checks the imports against the code structure figures (`docs/architecture/AGENTS.md`).

The rules apply to test files too, through `layerimport`. Most `depguard` rules skip test files; the ones that do not still apply. A test file may also import:

- a test tool package (`dbtest`, `api/frametest`, a directory ending in `test`, `example`); a test tool package has no import limit, its test files included
- for a test of a store of a server, the shared stores of that server (API server: `pipeline`, `search`, `standard`, `rbac`, `audit`, `writepos`; worker: `lease`, `listen`, `history`)
- for a test of an assembly package (`manager/app`, `manager/roleseed`, `worker/app`), every layer, the other server's store and `storageproxy/**` included; those of the API server (`manager/app`, `manager/roleseed`) import no runtime
- for the test of the deprecated `worker/historyimport`, anything: it checks the copy through the API server history store

## Layers

| Layer | Packages (under `internal/`) | Does | Does not | Defines |
|---|---|---|---|---|
| HTTP | `manager/app`, `api/middleware` | listen, request id, client address, log, panic recovery, authentication that puts `requestctx.Actor` in the context, then the write positions of the acting user (`WritePositions`) | decide an operation | none |
| api | `api/rest/<tag>`, `api/httpctx`, `api/graphql/resolver`, `api/compat`, `api/pageinput`, `api/rest/problem`, `api/validate` | convert types, check the input, map `errcode` to a response | check permission, write SQL, hold a business rule | the operation interfaces it calls |
| store | `store/common/db`, `store/api/<entity>`, `standard`, `search`, `graph` (`Writer`), `rbac` (`rbacstore`, `Gate`), `audit`, `schema`, `<store>/internal/sqlgen` | one entity operation as one transaction; query; error translation | hold a business rule | none |
| domain | `domain/...`, `query`, `patch`, `errcode` | the types every layer uses and the pure rules | open a transaction, run SQL, call outside | none |
| reconcile | `reconcile` | the worker's Reconciler (`reconcile/AGENTS.md`) | import a store, a runtime implementation, an entity package, the DB driver or `database/sql` | the interfaces of the triggers, the Machine and the failure record |
| machine | `worker/machines/<entity>` | The Machine of one entity and one file per Step: a Step runs a store operation and decides the result from the fact it returns | import a store or the DB driver; run a transaction | the store interface of its entity (implemented by `store/worker/<entity>`) |
| app address writer | `worker/appwrite` | writes a planned address of an app through the runtime, for the Machines that write ingress frontends (`doc.go`) | import a store, a machine or the DB driver | the runtime interface (`Addresses`) |
| auth plugin | `authplugin`, `authplugin/*` | the contract of a login method plugin (BEP-1101) and the plugins | import a store, an api or entity package, the DB driver or a global; open a connection or read the clock outside `Env` | the interfaces a plugin implements |
| data source plugin | `datasourceplugin`, `datasourceplugin/prometheus` | the contract of a data source plugin (BEP-1097) and its plugin | import a store, the DB driver or a global | the interfaces a plugin implements, `Reader` and `Creator` |
| storage proxy contract | `domain/storageproxy` | the files of the Storage Proxy operations (BEP-1100) as pure functions | read or write a file, open a connection, read the clock or import a store or an api package | the types the Manager worker and the Storage Proxy share |
| storage proxy client | `worker/storageproxyclient` | the client of the Storage Proxy api for the vfolder Machine (BEP-1100, `doc.go`) | import a store, `reconcile`, a machine or the DB driver | the key source and attempt store interfaces (implemented by `store/worker/storageproxy`) |
| storage proxy api | `api/storageproxy`, `api/storageproxy/clientfiles` | convert the generated request body to `domain/storageproxy` types; `clientfiles` is the generated server of the client file requests | check the HMAC (it has no key), hold a business rule | none |
| storage proxy binaries | `storageproxy/app`, `server`, `clientserver`, `executor`, `volume` | the two binaries of BEP-1100 (`storageproxy/app/doc.go`) | open a database connection, import a store, or start a goroutine outside `app` | `volume.Backend` (a CephFS or other backend implements it) |
| service definition | `domain/kernelentrypoint/servicedef` | app command and variables from a service definition (`doc.go`) | read a file, run a process or a prepare action; import more than the standard library and `domain/kernelentrypoint` | `Runner` for a prepare action |
| kernel entrypoint | `domain/kernelentrypoint` (the contract), `kernelentrypoint/app` | the resident process of a kernel container (`kernelentrypoint/app/doc.go`) | import anything of the module but the contract and `routine` | `Config`, the variables, the result and the exit codes |

### HTTP

- `manager/app/routes.go` registers the REST tags and the GraphQL endpoint under `/api`.

### api

- `api/httpctx` holds the cookies and the raw query and form of a REST handler.
- The api layer converts generated types and `domain` types, converts page arguments and checks the `validate` tags of the input.
- The store implements the interfaces of the operations that api calls.

### store

- The store of the API server (`store/api/<entity>`) also decides the permission in the transaction of the operation.
- It writes the permission graph, the audit record and the desired state history in that transaction (`store/api/AGENTS.md`).

### domain

- A rule reads in the store, computes in a domain function and writes in the store.
- What a shared package of `domain` holds is in its package comment.
- `domain/worker` holds the values the reconcile layer and the worker stores exchange (`Lease`, `Notification`, `Failure`) and the values an entity declares (`Row`, `Transition`).
- `domain/worker` imports only `domain/entity` and the standard library, and `domain/lifecycle` declares the purge transitions with it.

### reconcile

- The contract is in `reconcile/doc.go`: `Machine`, `Step`, `Action`, `LeaseStore`, `FailureStore`.

### Plugins

- The contract and the rules of each login method plugin are in the `doc.go` of its `authplugin` package. `authplugintest` holds the fake plugins and the contract tests every plugin runs.
- The `Provider` of the `ldap`, `webhook`, `oidc` and `oauth2` kinds is declared in its plugin package; `manager/app` and `worker/app` both register it.
- The auth plugins are outside the server core (depguard `authplugin`).
- `datasourceplugin` is checked by depguard `datasourceplugin`; its contract is in `datasourceplugin/doc.go`.

### Storage proxy

- The Storage Proxy api writes `.bai/requests/` and reads the state files and the heartbeat. It never holds a worker key.
- The Storage Proxy worker has no listening port.
- Every path of a volume goes through `os.Root`. A client path is opened by `volume.Tree` (openat), which follows no link.
- The two listeners (`storageproxy/server` for the Manager worker, `storageproxy/clientserver` for clients) serve none of each other's paths.
- The file token claims, their signature and verification are `domain/vfolder`.
- The app injects `worker/storageproxyclient` into the vfolder Machine, which defines the `StorageProxy` interface it uses.
- The app injects `worker/appwrite` into the Machines that write addresses as `appaddress.Writer`.

### Other rules

- The `worker/machines/<entity>` packages do not import each other (the `bai` analyzer `siblingimport`). Each imports only `reconcile` and `domain` (depguard).
- Signing lives in `domain/storageproxy`, not in `service/`: the request and state signatures are pure functions of bytes, keys and time, and both the Manager worker and the Storage Proxy binaries import it.
- Only the `app` packages, the reconcile and runtime base packages, `worker/environment` and `worker/kubernetesenv` import `internal/routine`.
- No package under `worker/` imports a store or the DB driver (depguard rule `worker`), except `worker/app` and the deprecated `worker/historyimport`.
- `worker/environment` and `worker/kubernetesenv` never import a store, a machine or the DB driver (`depguard` rules `worker-environment` and `worker-kubernetesenv` list what each may import).
- A service layer exists only for a synchronous call to an outside system or a signature with a key the server holds. What each `service/<entity>` does is in its `doc.go`.
- `service/<entity>` imports only `domain` and the library of the call, and reaches the database through a store interface it defines (`depguard` rule `service`).
- The store of the entity implements the interface and `manager/app` connects them.
- The package name of an entity subpackage carries the layer suffix (`domainstore`, `domainsrest`, `domainasm`), so it does not collide with the `domain` type package.
- `api/storageproxy/gen`, `api/rest/<tag>/gen`, `api/graphql/gen`, `store/**/internal/sqlgen` and `store/common/schema` are generated. Do not edit them. How the SQL ones are generated is in `store/common/sql/AGENTS.md`. How the API code is generated and registered is in `api/AGENTS.md`.
- `api/frametest` is the test entity of the API frame. Do not import it outside test files.
- Packages of different entities under `domain/` do not import each other; the `bai` analyzer `siblingimport` checks it. The same rule for the stores is in `store/AGENTS.md`.
  - The shared packages are exempt: `entity`, `query`, `patch`, `errcode`, `rbac`, `lifecycle`, `worker`, `entityext`, `resourceopts`, `metricsendpoint`, `export`, `metric`.

## Package guides

Read the `AGENTS.md` of a package before you work in it.

| Package | Content |
|---|---|
| `store/AGENTS.md` | Store layout guardrails and the index of the store package guides (store generation and query rules: `store/common/sql/AGENTS.md`) |
| `clients/AGENTS.md` | What a client of an outside system does and its import rules (BEP-1107) |
| `reconcile/AGENTS.md` | How to attach an entity to the reconcile layer and how to change its contract |
| `domain/AGENTS.md` | Where the kind and the ID type of an entity live (`domain/entity`, `domain/entity/<entity>`) |
| `domain/rbac/AGENTS.md` | `rbac.Operation.ActionName` |
| `domain/requestctx/AGENTS.md` | The request id and the client address in the context |
| `domain/entityext/AGENTS.md` | Entity extensions of an entity kind (BEP-1096): `settings`, the registry, the enabled state, query keys, and `domain/secret` |

## Assembly

| Package | Role | May import |
|---|---|---|
| `cmd/<binary>` | `main` only. Calls `app.Main` | `internal/<binary>/app` |
| `internal/<binary>/app` | Options → Complete → New, Start, Stop, Main | implementations, `assembly`, the generated GraphQL executor |
| `internal/assembly/<entity>` | builds store → REST handler of an entity | `domain`, `api`, `store` |
| `internal/routine` | `Group`: starts every goroutine with a context, joins them, turns a panic into an error (wraps `golang.org/x/sync/errgroup`) | standard library, `golang.org/x/sync/errgroup` |

- Read every setting into `Options`, check it in `Options.Complete`, and pass the completed value down as an argument. A layer package takes only its own `Options` or `Config`.
- Construction: shared dependencies (the pool, `rbacstore.Gate`, `audit.Recorder`, `graph.Writer`) are built once in `app` or `assembly` and injected through a `Deps` struct.
  - A store builds its own objects (sqlc `Queries`, a searcher, a `search.Spec`) in its constructor. No method constructs an object.
- Use no DI library, no `init()` registration and no global service. `go tool lint run` enforces the last two.
- A new layer package gets a `doc.go` with its contract. Do not change a `depguard` rule to make an import pass; move the type or the code.
- A test of a package with a database uses `dbtest.New`, or `dbtest.ReadOnly` for a check that writes nothing and reads query plans, and is skipped under `-short`.
- `dbtest.New` and `dbtest.ReadOnly` hold the rows of `dbtest/seed/minimum` only. A test makes any other row it reads.
- A test that passes fails on cleanup when it accessed a table of a `dbtest.New` database that its package does not register. `go generate ./tools/dbuses` registers a table the code names.
- A table the SQL of a test names fails even when a foreign key links it to a registered one.
- A test that traces a pool of `dbtest.New` keeps the tracer it has (`dbtest.Trace`).
- A package whose tests call `dbtest.New` or `dbtest.ReadOnly` commits the `uses_gen_test.go` that `go generate ./tools/dbuses` writes; a `TestMain` of the package calls `useTables()`.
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
- An API input takes a name as a `string` and its conversion code calls `Parse<Name>` (`api/AGENTS.md`, Input validation).

The `sqlc.yaml` overrides that type the columns are in `store/common/sql/AGENTS.md`. A new entity puts its kind and ID type in `domain/entity/<entity>` (`domain/AGENTS.md`).
