# store: Guardrails

The layout and the design background are in `KNOWLEDGE.md`. This document lists only the rules to keep and the tool that checks each one.

> Layer figures: [implementation](../../docs/architecture/code/implementation.svg).

## Layer rules

| Package | Does | Does not | Defines |
|---|---|---|---|
| `store/common/db`, `store/api/<entity>`, `standard`, `search`, `graph` (`Writer`), `rbac` (`rbacstore`, `Gate`), `audit`, `schema`, `<store>/internal/sqlgen` | one entity operation as one transaction; query; error translation | hold a business rule | none |
| `store/worker/<entity>`, `lease`, `listen`, `history` | the store of the worker: implements the store interfaces of the worker | import `store/api` | none |
| `store/common/...` | the store code both servers use | import `store/api` or `store/worker` | none |

## Documents

| Rule | Check |
|---|---|
| Do not add content about one entity or one package to `KNOWLEDGE.md`. Write it in the `KNOWLEDGE.md` of that package, with the package in its `sources` | review |

## Layout

| Rule | Check |
|---|---|
| `store/api` and `store/worker` do not import each other. A test file may import a test support package of the other | depguard, in test files `bai` `layerimport` |
| `store/common` does not import `store/api` or `store/worker`, in test files too | depguard |
| Entity code lives only in `store/api/<entity>` and `store/worker/<entity>`. `common`, `standard`, `pipeline`, `search`, `rbac`, `audit` and `writepos` do not import `domain/<entity>`, in test files too | depguard |
| `standard`, `pipeline` and `search`, their tests included, and the tests of `rbac`, `audit` and `writepos` import no `store/api/<entity>` | depguard |
| `store/api/<entity>` packages do not import each other, nor do `store/worker/<entity>` packages. A test file or a test-support package may import the test-support package of another entity (`<entity>test` or `<entity>storetest`, as `session/sessionstoretest`) | `siblingimport` |
| Inside `store/common` only `row` imports `graph` | depguard |

## API server store

| Rule | Check |
|---|---|
| The API server (`internal/api`, `internal/manager`, `internal/store/api`) reaches the database only through `pipeline`: outside it, no `pgx.BeginFunc`, `pgx.BeginTxFunc` or `pgxpool.Pool` method that begins a transaction or runs a query | forbidigo |
| Exception: test files and test support packages | review |
| Exception: the singleton load at startup (`rbacstore.LoadSingletons`), the write position read of the middleware and the record after a commit (`writepos`), and the wakeup sender (`wakeup.Notifier`) | review |
| Exception: the sender of the entity extension states (a `wakeup.Notifier` of the channel `entity_extensions`), which runs sqlc queries on the pool | review |
| A public method of a BEP-1086 standard operation calls a function of `standard`, in one line where no step is needed around the call. Only a non-standard operation calls `pipeline` directly | `bai` `standardop` (the call of an entity store), review |
| `standard.SignedInGet`, `SignedInBulkGet` and `SignedInSearch` make no permission decision. Only a catalog open to everyone (no owner, no scope, no permission type: metric presets and their categories) uses them | review |
| Exception to the row above: the search of data source names, which reads a separate type that holds the public columns only | review |
| Public methods are provided in `domain/capability` bundles. An operation that names its target by id has its single and Partial forms together | the bundle embedding of `api/<entity>api` and the assignment in `manager/app` (compile) |
| A scoped operation takes the scopes as its own argument (`query.Scope`) and runs with a `ScopeRequirement`. The scopes of its search condition come only from `Granted.Scopes` | review |
| `ListUnder`, the list field under one parent, takes the same argument and runs with a `ScopeEachRequirement` through `pipeline.ReadUnder` | review |
| A dangling field (history) runs with a `FieldRequirement` over its owners, and its condition is the owners the gate passed | review |
| `standard` writes the transition record and the wakeup from `Updated[T].Change`. An entity store does not call `history.Writer` or `wakeup`, except the first record of Create until Create moves to `standard` | review |
| A read writes no audit row and no write position. The exception is an export (`pipeline.ReadStream`): after its last flush it writes one audit entry and records the write position of that write | the read step list of `pipeline`, tests |
| A gateway create locks the execution environment, then the group, then frontends; an update the group (shared) first. A create and a purge lock the group `FOR NO KEY UPDATE`, which a new frontend (the group `FOR SHARE`) waits for | tests |

## Worker store

| Rule | Check |
|---|---|
| It reads and writes with its own sqlc queries. It calls `common/row` for a create or a purge and `common/history` for a transition record | review, tests |
| It writes the conditional update or delete and the transition record in one transaction | tests |
| It does not decide. A Step of `worker/machines/<entity>` passes the failure content of each fact to the operation and decides the result (`Done`, `Stale`, `Retry`, `Wait`); the store returns the facts. The precondition check and the effect are in the same transaction | review, tests |
| An entity store writes the successes and the failures of a batch with one `history.Writer.Record` in the transaction of the transition. `store/worker/history` (`reconcile.FailureStore`) records only the failures the loop finds: a Step that did not commit or returned a wrong result | review |
| A write does not check the lease term. The lock of the row with `state = From` applies a transition once | review, tests |
| Exception: `ReportFromEnvironment` of `store/worker/agent` reads the lease row `FOR SHARE` in its transaction and rejects a write under another term or holder | review, tests |
| Exception: `RecordObservation` of `store/worker/deployment` reads it so before it writes the ready replicas of a report, and leaves them out under another term or holder | tests |
| A placement locks each agent it picked `FOR SHARE` before it reserves on it, and reads its resource group, `schedulable` and whether the group selects its node label value again | tests |
| A change of the resource group of an agent holds the row lock of the agent before it reads, in a later statement, the sessions on it | tests |
| `ReportFromEnvironment` locks the environment `FOR KEY SHARE` and then the group it puts the agent in `FOR SHARE`, only while the group belongs to the environment | tests |
| A first `Report` of an agent locks its resource group `FOR SHARE` and rejects a group with a cluster | tests |
| A change of the cluster of a resource group locks the previous and the new cluster in the order of their ids (`groupcluster.LockClusters`), then the group | tests |
| A claim of an ingress frontend locks the resource group of its target `FOR SHARE`, after the target and before the ingress gateway groups. A change of where its routes go locks the group and then counts the frontends | tests |
| The first cluster of a resource group moves no route and pends the frontends of the group (`ingressclaim.Writer.PendResourceGroup`) | tests |
| A session create locks the ingress gateway groups of its list `FOR SHARE` before its resource group. A write that locks a resource group stronger than `FOR SHARE` does not then wait for an ingress gateway group | review |
| A device report locks the device models of the device rows it writes `FOR KEY SHARE` in the order of their ids, before it locks an agent, capacity or device row, and reads them again after the lock | tests |
| `store/worker/lease` writes the `leases` table, and the reads of it outside are the checks of `ReportFromEnvironment` and `RecordObservation` | review, tests |

### Worker store packages

The worker's store packages are under `store/worker/`. `lease`, `listen` and `history` are shared packages, not entities; `siblingimport` treats them like the shared packages of `store/api`.

| Package | Implements | Table |
|---|---|---|
| `worker/lease` (package `leasestore`) | `reconcile.LeaseStore`. The times come from the database clock | `leases` |
| `worker/listen` (package `listenstore`) | `Listener`, a routine the worker app starts. It sends the notifications on `Notifications` (`reconcile.Deps.Notifications`), connects again after a loss and pings an idle connection | none (a LISTEN connection on `wakeup.Channel`) |
| `worker/identityrecheck` (package `workeridentityrecheck`) | the store of `worker/identityrecheck`, static SQL because the worker has no acting user | `user_identities`, `auth_providers`, `login_sessions`, `user_tokens`, `login_history` |
| `worker/identityrecheck` | `Claim` takes the due identities with `FOR UPDATE SKIP LOCKED` and moves `rechecked_at` | the same |
| `worker/identityrecheck` | `ReplaceToken` writes a refresh token only while the stored value is the one read. `Revoke` revokes the sessions and tokens of the user in the lock order user, session, token | the same |
| `worker/releasedfrontend` (package `workerreleasedfrontend`) | the store of `worker/periodic/releasedfrontend`. `Remove` is called once the routes are deleted, `RecordGroup`/`RecordSession` after a Service delete | `ingress_frontends`, `ingress_backends`, `ingresses`, `runtime_objects` |
| `worker/accesslogin` (package `workeraccesslogin`) | the store of `worker/periodic/accesslogin`. Deletes the logins with an expired code and those of ended login sessions, skipping a row another transaction holds | `ingress_access_logins`, `login_sessions` |
| `worker/gatewayauth` (package `workergatewayauth`) | the store of the ext_authz settings of the Gateways (BEP-1092). A token hash is saved before the cluster is written | `ingress_gateway_auths`, `ingress_component_tokens` |
| `worker/history` (package `workerhistory`) | `reconcile.FailureStore`. Records a failure without a condition | `transition_history` |
| `worker/history` | A repeated failure of an attempt that did not move the row (`from_state` equal to `to_state`) raises `attempts` of the last failure row of its phase after the last state change instead of adding a row | the same |
| `worker/sessionapp` (package `workersessionapp`) | the store of `worker/periodic/sessionapp`. `Claim` takes the next `pending` request with `FOR UPDATE SKIP LOCKED`; `Finish` writes only a `running` one | `session_app_requests` |
| `store/worker/<entity>` | the store interface defined by `worker/machines/<entity>` (candidates, the current state, one transition in one transaction) | the tables of the entity |

## common

| Rule | Check |
|---|---|
| `row`, `graph`, `history`, `groupcluster`, `ingressuse`, `ingressaddress`, `globalsettings`, `replicaallocation`, `replicausage`, `vfoldermount` and `sessionprofile` run in the transaction of the caller and do not open one | review |
| A replica without a session writes its allocations and device records through `replicaallocation`, which keeps the used quantity of its agent | review, tests |
| What replicas without a session hold against the usage limits is computed by `replicausage` only; the limit checks and the usage queries add it to the sessions | review, tests |
| Only `groupcluster` writes `resource_groups.execution_environment_id` and `resource_group_node_label_values`. A caller that writes the cluster row locks it first, then the group (`Lock`, `Set`) | review, tests |
| A create of a domain or a project links the default authenticated ingress gateway group: `ingressuse.DefaultFor`, then `row.LinkCreated` | tests |
| A write that moves the default mark of an ingress gateway group takes `ingressuse.LockDefault` before the lock of a group, and an update locks the previous and the new default in the order of their ids | tests |
| `vfoldermount` reads what decides a mount of a vfolder and holds the one storage policy check of a volume (file tokens and mounts). The decision is `vfolder.CheckMount` of `domain/vfolder`; a store that mounts a vfolder calls both | review, tests |
| `sessionprofile` reads the session profiles in the order of the session create and the replica creation (`api/recipe` has a copy) and the policies of the group assignments. It decides no permission and translates no database error | review, tests |
| `runtimeobject` (`runtime_objects`, `runtime_observations`) is called by the worker (registration, comparison of missed reports, purge) and by the API server (reports, the first report of an object) | tests |
| A `runtimeobject` report overwrites the latest values only when `observed_at` is newer and adds a history row only when the state changes | tests |
| `wakeup.Notifier` sends after the commit, on its own connection of the primary pool | tests |
| `ingressclaim` writes `ingresses`, `ingress_backends`, `ingress_frontends` and their name and port rows, `deployments.traffic_applied_at`, and a removed frontend's runtime objects, in the caller's transaction, and imports no `domain/<entity>`: the caller passes the format rules | depguard, tests |
| `ingressclaim` creates an ingress with its backend and writes its graph node through `row` (`row.Graph`). The retention of sessions calls `DeleteIngresses` before it removes the node of a session. The purge of a deployment that still has an ingress is a conflict | tests |
| `ingressclaim` locks the ingress gateway group (`FOR SHARE`), then the backend, then writes the frontend, its name row and its port row | tests |
| A change of a frontend in `ingressclaim` locks the current, previous and new groups of the frontends of the backend `FOR SHARE` in the order of their ids, then the backend, then the frontends, and is rejected when a frontend has a group it did not lock | tests |
| A change of frontends or previous addresses goes through `ingressclaim`, which syncs the ingress gateway scopes under the lock of the target or the backend. `ClosePrevious` takes no group lock: a registration pends the frontends before it reads them | tests |
| `ingressclaim.Writer.Pend` changes the state alone and locks only the frontends | review |
| `ingressclaim.Create` locks a session target `FOR SHARE` first and rejects an ended one. The worker releases the frontends of a session in the transaction that ends it (`ReleaseSessionFrontends`), and deletes the backends last: the session lock orders it with `Create` | tests |
| A writer of an external object of a frontend registers it in `runtime_objects` with the target `ingress_frontend` and the frontend id, under the row lock of the session | review |
| A statement that writes several rows of `ingress_frontends` locks them first in the order of their ids | tests |
| A write of a deployment reads the default group with `ingressuse.Default` before the lock of any ingress gateway group. A create with a list of ingress frontends does not read it and locks the groups in the order of their ids | review |
| The actor of a transition record is the actor of the context (`requestctx.ActorFrom`). A context with no actor is an error and writes no row | tests |

## All packages

- A read transaction is `REPEATABLE READ READ ONLY`; a write transaction is `READ COMMITTED` with row locks. The tx step of `pipeline` sets them, and no other code sets an isolation level.
- A store package passes no operation as a function-typed field, function argument or function literal.
- Exceptions: an argument of a function outside this module (`pgx.BeginFunc`, `pgx.CollectRows`) and a helper inside a package that does not express an operation (the clock of `db.Replay`, the walk of `plan`).

## Tests of an entity store

The criteria are in "Database tests of an entity" of `/test-guide`.

| Rule | Check |
|---|---|
| The database tests of an entity hold one basic flow, one permission refusal and the rules of the entity. Each read and each operation that does not call `standard` also has its refusal | review |
| A case of a shared behavior goes in the test of `search`, `pipeline` or `standard`, which holds no case of one entity | depguard (no entity import), review |
| Test data that several entities need comes from `internal/dbtest/seed`. A test that writes nothing may use `dbtest.ReadOnly` | review |
| A test of a shared store takes a domain rule or a read of another layer it checks against from `internal/dbtest/ruletest` | review |

## Package guides

| Package | Content |
|---|---|
| `api/AGENTS.md` | The API server store: the steps of one operation, and `rbac`, `audit`, `graph`, `history` that only this store calls |
| `common/db/AGENTS.md` | Pools, transactions and the read targets (BEP-1094) |
| `common/sql/AGENTS.md` | Store generation, query rules, typed columns and SQL checks |
| `common/row/AGENTS.md` | The spec families an entity declares and the write functions that run them (create, update, purge, relation) |
| `api/search/AGENTS.md` | The search frame: `Spec`, `Cond`, scope, page, total, order |
| `api/writepos/AGENTS.md` | The write positions (user LSN, permission LSN) a read on a standby has to see |
| `common/wakeup/AGENTS.md` | The wake-up `NOTIFY` that tells a reconciler of the worker, after a commit, that an entity type has work |
| `api/entitylabel/AGENTS.md` | The reads of the labels of every entity (`entity_labels`): the list under several owners of one entity type. The `labels` condition of a search is `search.Labels` |
| `api/entityext/AGENTS.md` | The enabled states of the entity extensions (BEP-1096): enable and disable by a superadmin, the `NOTIFY` and the listener that keep the API servers in step, and the load at startup |

`common/secretcol` encrypts and decrypts one `secret` column with `domain/secret`; the store that owns the table builds one `Column` per secret column, and the associated data is `<table>.<column>`.
`common/secretcol/secretfile` reads the config file for the `app` packages. A store does not import it (`tools/dbuses`).
