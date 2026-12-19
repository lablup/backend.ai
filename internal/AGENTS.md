# Go server layers

The manager and the worker are built from the layers below. A request flows from the top layer to the bottom one (api, store, domain), and every layer exchanges `domain` types. The import rules are enforced by golangci-lint `depguard` (`.golangci.yml`); a test file is outside them.

## Layers

| Layer | Packages (under `internal/`) | Does | Does not | Defines |
|---|---|---|---|---|
| HTTP | `manager/app` (`routes.go` registers the REST tags and the GraphQL endpoint under `/api`), `api/middleware` | listen, request id, client address, log, panic recovery, authentication that puts `requestctx.Actor` in the context, then the write positions of the acting user (`WritePositions`) | decide an operation | none |
| api | `api/rest/<tag>`, `api/httpctx` (cookies and the raw query and form of a REST handler), `api/graphql/resolver`, `api/compat`, `api/pageinput`, `api/rest/problem`, `api/validate` | convert generated types and `domain` types, convert page arguments, check the `validate` tags of the input, map `errcode` to a response | check permission, write SQL, hold a business rule | the interface of the operations it calls (the store implements it) |
| store | `store/common/db`, `store/api/<entity>`, `standard`, `search`, `graph` (`Writer`), `rbac` (`rbacstore`, `Gate`), `audit`, `schema`, `<store>/internal/sqlgen` | one entity operation as one transaction; query; error translation. The store of the API server (`store/api/<entity>`) also decides the permission and writes the permission graph, the audit record and the desired state history in that transaction (`store/api/AGENTS.md`) | hold a business rule | none |
| domain | `domain/entity`, `domain/<entity>`, `domain/rbac`, `domain/requestctx`, `domain/lifecycle`, `domain/buildinfo`, `query`, `patch`, `errcode` | the types every layer uses and the pure rules (read in the store, compute in a domain function, write in the store). `domain/lifecycle` holds the state (ready, deleted, purging), the desired state (purged) and the conflict errors that every entity with a soft delete shares. `domain/entityext` holds `Settings`, the registry and the shapes of the entities with entity extensions, and `domain/secret` the stored form of a secret (BEP-1096, BEP-1065). `domain/resourceopts` holds the size parser and the resource option rule that the session, deployment and revision preset packages share | open a transaction, run SQL, call outside | none |
| reconcile | `reconcile` | The worker's Reconciler: while it holds the lease, runs the registered Machines on a notification or a period. The contracts `Machine`, `Step`, `Action`, `LeaseStore`, `FailureStore` (`reconcile/doc.go`, `reconcile/AGENTS.md`) | import a store, a runtime implementation, an entity package, the DB driver or `database/sql` | the interfaces of the triggers, the Machine and the failure record |
| machine | `worker/machines/<entity>` | The Machine of one entity and one file per Step: a Step runs a store operation and decides the result from the fact it returns | import a store or the DB driver; run a transaction | the store interface of its entity (implemented by `store/worker/<entity>`) |
| auth plugin | `authplugin`, `authplugin/classify`, `authplugin/password`, `authplugin/ldap`, `authplugin/webhook`, `authplugin/authplugintest` | the contract of a login method plugin (BEP-1101): `Provider`, `Method` and its forms `CredentialMethod`, `RedirectMethod`, `RequestMethod`, the optional `Refresher`, `Logouter`, `BackchannelLogouter`, the `Assertion`, the error values and types, the `Env` a plugin gets, and the registry slot of the entity extension kind `auth_provider`. `classify` is the error boundary that tells which contract error an error is (`Classify`). `password` is the credential method of the kind password; it imports `authplugin` only and gets its users and its password check through interfaces the assembly passes in. `ldap` (bind check, `Refresher`) and `webhook` (signed request, `input_required`) import `authplugin`, `domain/entityext` and the standard library. `ldap` talks to the directory through the `Directory` interface it defines, which `service/ldapclient` (the wrapper of the LDAP library) implements and the assembly gives to `ldap.Provider`; their `Provider` is declared in the package, and `manager/app` and `worker/app` register it. `authplugintest` is the fake plugins and the contract tests every plugin runs | import a store, an api package, an entity package, the DB driver or a global; open a connection or read the clock outside `Env` (depguard `authplugin`) | the interfaces a plugin implements (the plugins are outside the server core) |
| storage proxy contract | `domain/storageproxy` | the request file, the state file and the heartbeat of the Storage Proxy operations (BEP-1100), their normalization, the worker key HMAC and the expiry check, as pure functions that take the bytes, the keys and the time | read or write a file, open a connection, read the clock or import a store or an api package | the types both the Manager worker and the Storage Proxy binaries use |
| storage proxy client | `worker/storageproxyclient` | the client of the Storage Proxy api for the vfolder Machine (BEP-1100): signs the operation requests with the worker key, sends them with the component token, reads the states and verifies each with the worker keys, and numbers the attempts, kept through the attempt store interface it defines | import a store, `reconcile`, a machine or the DB driver | the key source and attempt store interfaces it defines (implemented by `store/worker/storageproxy`); the app injects the client into the Machine, which defines the `StorageProxy` interface it uses |
| storage proxy api | `api/storageproxy` | convert the generated request body of the Storage Proxy api (`api/storageproxy/storage-proxy.yaml`) to `domain/storageproxy` types | check the HMAC (it has no key), hold a business rule | none |
| storage proxy binaries | `storageproxy/app` (assembly of `cmd/storage-proxy-api` and `cmd/storage-proxy-worker`), `storageproxy/server` (the api handler), `storageproxy/executor` (the worker's verify, claim, run and cleanup of one volume), `storageproxy/volume` (the `Backend` interface, vfs, the `.bai/` files) | the api writes `.bai/requests/` and reads the state files and the heartbeat, never holds a worker key; the worker has no listening port; every path of a volume goes through `os.Root` | open a database connection, import a store, or start a goroutine outside `app` | `volume.Backend` (a CephFS or other backend implements it) |

- `domain/worker` holds the values the reconcile layer and the worker stores exchange (`Lease`, `Notification`, `Failure`) and the values an entity declares (`Row`, `Transition`). It imports only `domain/entity` and the standard library, and `domain/lifecycle` declares the purge transitions with it.
- The `worker/machines/<entity>` packages do not import each other (the `bai` analyzer `siblingimport`). Each imports only `reconcile` and `domain` (depguard).
- Signing lives in `domain/storageproxy`, not in `service/`: the request and state signatures are pure functions of bytes, keys and time, and the Manager worker and the Storage Proxy binaries import the same package, so neither side needs a store interface or an outside call, which are what `service/` is for.
- Only the `app` packages, the reconcile and runtime base packages , `worker/environment` and `worker/kubernetesenv` import `internal/routine`. `worker/environment` and `worker/kubernetesenv` import only `domain`, `reconcile`, `routine` and the runtimes, never a store, a machine or the DB driver (`depguard` rules `worker-environment` and `worker-kubernetesenv`).
- A service layer exists only for a synchronous call to an outside system or a signature with a key the server holds: `service/<entity>` imports only `domain` and the library of the call, and reaches the database through a store interface it defines (`depguard` rule `service`). `service/metricpreset` is the first: it runs a metric preset against the metric store. `service/notification` sends the notification messages and the test messages of the API server, and `worker/app` connects its senders to the worker too. `service/authprovider` runs the connection test of the login method instances (a call to the plugin of the kind) and reads the form of a kind for the addresses the store takes as a domain interface. `service/ldapclient` is the LDAP library behind that interface, with standard library types only in its signatures since a service names no plugin type. `service/login` is the login of `/v2/auth` (BEP-1101), with the TOTP second factor: it verifies a credential through `login.Methods`, an interface in `domain/login` as `service/authprovider` takes its `Method` and `Configurer` from the domain, and the adapter over the plugins is in `manager/app`. The kind `password` (`passwordProvider` in `manager/app`) builds the method of `authplugin/password`; the kinds `ldap` and `webhook` are the `Provider` of their packages. The store of the entity implements the interface and `manager/app` connects them.
- The package name of an entity subpackage carries the layer suffix (`domainstore`, `domainsrest`, `domainasm`), so it does not collide with the `domain` type package.
- `api/storageproxy/gen`, `api/rest/<tag>/gen`, `api/graphql/gen`, `store/**/internal/sqlgen` and `store/common/schema` are generated. Do not edit them. How the SQL ones are generated is in `store/common/sql/AGENTS.md`. How the API code is generated and registered is in `api/AGENTS.md`.
- `api/frametest` is the test entity of the API frame. Do not import it outside test files.
- Packages of different entities under `domain/` (except `entity`, `query`, `patch`, `errcode`, `rbac`, `lifecycle`, `worker`, `entityext`, `resourceopts`) do not import each other; the `bai` analyzer `siblingimport` checks it. The same rule for the stores is in `store/AGENTS.md`.

## Package guides

Read the `AGENTS.md` of a package before you work in it.

| Package | Content |
|---|---|
| `store/AGENTS.md` | Store layout guardrails and the index of the store package guides (store generation and query rules: `store/common/sql/AGENTS.md`) |
| `reconcile/AGENTS.md` | How to attach an entity to the reconcile layer and how to change its contract |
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
- Construction: shared dependencies (the pool, `rbacstore.Gate`, `audit.Recorder`, `graph.Writer`) are built once in `app` or `assembly` and injected through a `Deps` struct. A store builds its own objects (sqlc `Queries`, a searcher, a `search.Spec`) in its constructor. No method constructs an object.
- Use no DI library, no `init()` registration and no global service. `go tool lint run` enforces the last two.
- A new layer package gets a `doc.go` with its contract. Do not change a `depguard` rule to make an import pass; move the type or the code.
- A test of a package with a database uses `dbtest.New` and is skipped under `-short`.

## Typed ids and names

An id or a name that finds or refers to another row has its own Go type per entity, in the database code too: a value of another kind, a `uuid.UUID` or a `string` variable does not compile where it is not expected.

| Value | Type | Rule |
|---|---|---|
| Id | `entity.ID[K]` (`DomainID`, `UserID`), `entity.FieldID[F]` | Reads with `Scan` and writes as a bind argument. A NULL read into one is an error (`entity.ErrNullID`): read a nullable column into `*DomainID`. No `Value`: `domain` does not import `database/sql/driver` |
| Name | A string type with `KeyName` per entity (`entity.DomainName`) | Make it from a string only with `entity.Parse<Name>`, which checks the format (`ParseDomainName`: 1 to 64 characters, valid UTF-8, no NUL, the size of `domains.name`). A constant (a string literal or a `const`) converts directly. A value read from the database is not checked again. An API input takes it as a `string` and its conversion code calls `Parse<Name>` (`api/AGENTS.md`, Input validation). the `bai` analyzer `nameconversion` rejects any other conversion |
| Mixed kinds (permission graph, `rbacstore.Gate`, the scope list of `search`) | `entity.RuntimeID` | Convert with `entity.As[K]` where one kind is expected |

The `sqlc.yaml` overrides that type the columns are in `store/common/sql/AGENTS.md`.
