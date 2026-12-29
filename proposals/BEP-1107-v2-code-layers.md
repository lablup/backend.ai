---
Author: HyeokJin Kim (hyeokjin@lablup.com)
Status: Draft
Created: 2026-12-29
Created-Version: 26.10.0
Target-Version:
Implemented-Version:
---

# v2 Code Layers

## Goals

Split the v2 Go code into five layers (assembly, entry, operation, implementation and shared) joined by ports, and check the import direction between packages against structure diagram data.

| Goal | Current | Done when | Related issue |
|---|---|---|---|
| Layers and ports | Not present. The five layers are not defined (`internal/AGENTS.md`) | Every package of `internal/` belongs to one box of the structure diagram | BAI-3116 |
| Packages for external calls | Not present. There is no client package per external system (`internal/`) | External request code is in `clients/<system>`, except the IdP HTTP of auth | (no issue yet) |
| Implementation selection by kind | Not present. The packages that select an implementation have no common place (`internal/`) | A kind is added by adding `providers/<capability>/<impl>` and registering it in assembly | (no issue yet) |
| Structure check | Not present (`tools/lint/rules/`) | An import that the structure diagram does not have fails `go tool lint run` | BAI-3116 |
| Switch of an alembic DB to goose | Takeover only. The resulting schemas of the two DBs are not compared (`internal/store/common/migrate/`) | `migrate up` gives the same schema on a DB at the latest 26.10 head and on an empty DB | BAI-3343 |

## Non-goals

- Measuring migration time and verifying against the staging DB: a separate Epic handles it.
- A migration that rewrites a large table only once: decided after the time measurement.
- Moving the old history: BEP-1095 covers it.
- Common entity parts such as the resource quantity check: work outside this BEP.
- Caching the result of a client call in the DB: not covered.
- Layers of the Storage Proxy: they follow BEP-1100 and do not change.

## Design

### Layers and ports

![Layers of the API server](BEP-1107/api-server.svg)

![Layers of the worker](BEP-1107/worker.svg)

| Layer and what it does | API server | worker | May import |
|---|---|---|---|
| Assembly: creates implementations, passes them into ports, and starts and stops the server (listener, `http.Server`, mounting the handlers of the entry layer) | `apiserver/app` (now `manager/app`), `manager/roleseed`. Executable `cmd/manager-api` (now `cmd/manager`) | `worker/app`. Executable `cmd/manager-worker` (now `cmd/worker`) | Every layer. For store, its own server's and `store/common` |
| Entry: receives a request, a lease or a wake-up and calls an operation | `api/middleware`, `api/rest/<tag>` (with `gen`), `api/graphql` (with `resolver` and `gen`) | `reconcile.Worker` | Entry, operation and shared. `reconcile` imports shared |
| Operation: defines one operation and its ports | `api/<entity>api` | `worker/machines/<entity>`: the next Step of one entity that received a wake-up. `worker/periodic/<name>`: run once per interval by the one worker that holds the lease, with no state per entity, and registered with `RegisterPeriodic` (now `RegisterRoutine`) | Shared. A Machine and a periodic job also import the contract of `reconcile` |
| Implementation: implements the ports | `store/api`, `store/common`, `clients`, `providers/<capability>/<impl>` | `store/worker`, `store/common`, `clients`, `providers/<capability>/<impl>` | `store`: shared, `store/common`, the shared stores of its server (API server: `pipeline`, `search`, `standard`, `rbac`, `audit`, `writepos`; worker: `lease`, `listen`, `history`). `clients`: `domain`, `routine`, call libraries. `providers`: shared, packages of the same capability, `clients` (assembly passes the values). `providers/runtime` also `reconcile` (Clock, LeasedSet). `clients` and `providers` do not import store |
| Shared: types, contracts and utilities that several layers use | `domain`, `specbuilder`, `routine`, the contract of `providers/<capability>` (with `providers/auth/classify`), `api/rest/problem`, `api/restfilter`, `api/validate`, `api/graphql/scalar`, `api/pageinput`, `api/httpctx`, `api/compat` | `domain`, `specbuilder`, `routine`, the contract of `providers/<capability>` | `domain`: `domain`. `routine`: nothing. `specbuilder`: `domain`, format libraries. Contract: `domain`, `routine`, contracts of the same capability. `api` utilities: `domain`, `api` utilities |
| Test tools: helpers that tests use | `dbtest`, `api/frametest`, packages whose name ends in `test` such as `*plugintest`, `*apitest` and `*storetest`, `example` | Same | No limit. Test files import these packages |
| Storage Proxy: layers in BEP-1100 | `storageproxy/**`, `api/storageproxy/**` (a separate binary) | Not applicable | Its own packages, shared, `api/middleware` |

| Item | Rule |
|---|---|
| Ports | The operation layer defines store and client ports, and uses the contract of `providers/<capability>` for a provider. The implementation layer implements them and assembly passes them in |
| Where no port is defined | `domain` does not define a port that `clients` or `providers` implement (`registryclient` is the contract of `providers/containerregistry`). A store makes no external call and defines no external port. The calls of `metricchart.QueryChecker` and `authprovider.Addresser`, and `metricpreset.QueryChecker` itself, move to `<entity>api`, and `Metrics` of `store/worker/deployment` moves to a port of the deployment Machine |
| Test files | The rules of every layer also apply to test files, except in test tool packages. A test that joins layers, or a client and the Storage Proxy, goes in an assembly package, and that test file may also import the other server's store and `storageproxy/**` |
| Shared stores | They import no entity domain. `store/api/audit` defines the masking interface, assembly passes in the implementation, and the policy is read in the same transaction as the record |
| Assembly limit | `apiserver/app` does not import `clients/kubernetes` or `providers/runtime` |
| Composition and permission | There is no service layer. A composition that calls an external system after the transaction of the store decision ends, and the login flow, are decorators of `<entity>api`. The store decides permission, and a decorator does not import the Ops of another entity |
| Data build | `specbuilder` turns input into domain values and does not call the DB or an external system directly. `specbuilder/modeldefinition` parses and reads files, and it reads them through its own `Files` port |

manager is used as the name of the product, not of a server. The entity groups and relations of the architecture guide do not change. The "Code layer and import" row of the guide will refer to this BEP and the structure diagrams.

### External calls and implementation selection

| client (new package) | What it does | Server that uses it | Current code |
|---|---|---|---|
| `clients/kubernetes` | Runs and watches kernels and networks and writes HTTPRoutes through the kube API | worker | `runtime/kubernetes` |
| `clients/storageproxy` | Signing a file token: the API server signs it with the key of each Storage Proxy and gives it to the client of the user (SDK, CLI, browser), which sends the request (format and keys as in BEP-1093 and BEP-1100). Reading one file: the API server puts a short-lived file token that allows only that path in the `Authorization` header and receives the file from `GET /v1/files/content` of the listener for users. vfolder operations, usage and reading a file: the worker sends them with the authentication of BEP-1100 | API server, worker | `worker/storageproxyclient`, `service/vfolder` |
| `clients/containerregistry` | HTTP, SigV4 signing | API server, worker | `service/containerregistry` |
| `clients/prometheus` | Prometheus HTTP | API server, worker | `datasourceplugin/prometheus` |
| `clients/ldap` | LDAP requests | API server, worker | `service/ldapclient` |
| `clients/webhook` | webhook HTTP | API server, worker | `service/notification` |
| `clients/email` | SMTP sending | API server, worker | `service/notification` |

| provider (new package): implementations | Row that selects the kind | Server that uses it | Current code |
|---|---|---|---|
| `providers/metric`: `prometheus` (with PromQL composition and scope conditions) | `data_sources.kind` (`signal` is `metric`) | API server, worker | `datasourceplugin`, `service/metricquery`, `metricpreset`, `metricchart` |
| `providers/log`: `victorialogs` (BEP-1103) | `data_sources.kind` (`signal` is `log`) | API server, worker | Not present yet |
| `providers/runtime`: `registry`, `kubernetes`, `fake` | `execution_environments.kind` | worker | `worker/environment`, `worker/kubernetesenv`, `runtime/fake` |
| `providers/notification`: `webhook`, `email` | `notification_channels.type` | API server, worker | `service/notification` |
| `providers/containerregistry`: `v2`, `harbor`, `ecr` | `container_registries.type` | API server, worker | `service/containerregistry` |
| `providers/auth`: `oidc`, `oauth2`, `ldap`, `password`, `webhook` (common code `oauthkit`) | `auth_providers.kind` | API server, worker | `authplugin` |

`clients/<system>` only sends a request and receives the response and imports `domain`, `routine` and call libraries, while `providers` select an implementation by the kind of the row and convert the result into domain values, with the contract in the capability directory and the implementations registered by assembly. `providers/runtime/registry` does not import `kubernetes` or `fake` and receives the Factory that assembly creates, and `clients/kubernetes` and `providers/runtime` are for the worker only, so no package of the API server imports them. The IdP HTTP of auth is called through the `Env` of BEP-1101 and does not move to `clients`.

### Switch of an alembic DB to goose

| DB state | `migrate up` |
|---|---|
| No goose record and `alembic_version` is the latest 26.10 head | Marks `0001` as applied and runs from `0002` |
| No goose record and `alembic_version` is another value | Stops with a message to upgrade to the latest 26.10 with alembic |
| Empty DB | Runs from `0001` |

The switch to goose is a deployment with downtime after upgrading to the latest 26.10 with alembic, and CI compares the resulting schema of a 26.10 DB and an empty DB.

### Structure check

| Structure diagram data (`docs/architecture/code/`, new path) | Meaning |
|---|---|
| Diagram | 1 depth (API server, worker, Storage Proxy) and 2 depth (per layer). `tools/figure` draws it as SVG |
| Box | A package path. Wildcards are used |
| Line | A solid line is an allowed import, a dashed line is a port call (not an import). The check reads the solid lines |
| `planned` box | In the target, with no package yet |
| `deprecated` box | A package that will be removed. Current imports to it stay as lines and no new line is added |
| `tools/lint` analyzer | Checks that every package belongs to one box and that each real import stays in the box or follows a line. `siblingimport` checks imports between entity packages |

| Rule | Where it is written |
|---|---|
| Import direction between layers | Structure diagram data |
| Limits on importing external libraries | `.golangci.yml` |
| Directions not yet moved into the data during the transition | depguard of `.golangci.yml` |
| DB access outside pipeline | lint. A store of the API server receives the run function of pipeline instead of the pool, and a call that passes the pool to sqlc is rejected |
| Calls to the store entries that skip the single permission decision (`WriteAsWorker`, `WriteAsLogin`, `ReadSignedIn`, `ReadSignedInBulk`, `ReadPublic`, `ReadPublicSearch`, `ReadReadable`, `standard.SignedIn*`) | lint. The allowed cases are in `store/api/pipeline/AGENTS.md`, the method list is an analyzer setting |

Each rule is written in one place, and an allow list is not extended to pass the check. Moving code without changing the state of a box fails the check, so the diagram and the code change together.

## Impact

- Deployment: scripts and documents change for the executable names and the downtime deployment after alembic 26.10.
- Open PRs: the steps that move packages cause path conflicts.
- BEP-1085: changes the `service`, `runtime` and test rules, and drops `assembly` and `contract`.
- BEP-1096: the per-kind interfaces that `providers` implement are not placed in domain.
- BEP-1099, 1100: reading one file is allowed as a request from Manager api to the Storage Proxy.
- BEP-1097, 1099, 1101, 1103: sets the package places of data source, runtime, auth and log.

## Implementation Order

1. Rules and check (BAI-3116): structure diagrams, first rules, test cleanup, audit, store entry lint
2. Move ports, `clients`, `providers` and `specbuilder` (after 1): meets the external call goal
3. Switch an alembic DB to goose (after 1): meets the alembic DB goal
4. Move composition and login to `<entity>api` (after 2): `siblingimport` checks imports between Ops
5. Remove service and rename the servers, periodic and `providers/runtime` (after 4)

## References

- [BEP-1085](BEP-1085-v2-go-code.md): current layer rules
- [BEP-1095](BEP-1095-v2-transition-history.md): state transition history
- [BEP-1096](BEP-1096-v2-pluggable-implementations.md): implementation registration
- [BEP-1097](BEP-1097-v2-metrics.md): metric data source
- [BEP-1099](BEP-1099-v2-kubernetes-runtime.md): runtime
- [BEP-1100](BEP-1100-v2-storage-proxy.md): Storage Proxy
- [BEP-1101](BEP-1101-v2-login-methods.md): login methods
- [BEP-1103](BEP-1103-v2-logs.md): log data source
- [v2 architecture guide](../docs/architecture/KNOWLEDGE.md)
