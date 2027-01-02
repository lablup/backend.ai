---
name: store-layout
type: design-rationale
description: The store layout (api, worker, common), the capability bundles, the row interfaces and the rules that span packages
scope: internal/store
keywords: [store/api, store/worker, store/common, capability, row, search, history, purge, row.Conflict, common/row]
sources:
  - internal/store/api/audit
  - internal/store/api/entityext/listener.go
  - internal/store/api/entityext/notifier.go
  - internal/store/api/entityext/store.go
  - internal/store/api/pipeline/operation.go
  - internal/store/api/pipeline/public.go
  - internal/store/api/pipeline/readable.go
  - internal/store/api/pipeline/under.go
  - internal/store/api/pipeline/worker.go
  - internal/store/api/rbac
  - internal/store/api/search/aggregate.go
  - internal/store/api/search/cond.go
  - internal/store/api/search/partition.go
  - internal/store/api/search/relation.go
  - internal/store/api/search/search.go
  - internal/store/api/search/stream.go
  - internal/store/api/standard/rows.go
  - internal/store/api/standard/signedin.go
  - internal/store/api/writepos
  - internal/store/common/graph/graph.go
  - internal/store/common/graph/preset.go
  - internal/store/common/graph/relation.go
  - internal/store/common/history/history.go
  - internal/store/common/plan/plan.go
  - internal/store/common/row/graph.go
  - internal/store/common/row/spec.go
  - internal/store/common/row/write.go
  - internal/store/common/secretcol/config.go
  - internal/store/common/secretcol/secretfile/read.go
  - internal/store/common/secretcol/secretcol.go
  - internal/store/common/sql/doc.go
  - internal/store/common/wakeup/wakeup.go
  - internal/store/worker/history
  - internal/store/worker/lease
  - internal/store/worker/listen
  - internal/domain/capability
  - internal/domain/lifecycle
  - internal/domain/query
  - internal/domain/rbac
  - internal/domain/requestctx
  - internal/domain/secret
  - internal/domain/worker
  - proposals/BEP-1084-v2-architecture.md
  - proposals/BEP-1086-v2-api.md
  - proposals/BEP-1086/aggregate.md
  - proposals/BEP-1086/auth.md
  - proposals/BEP-1086/bulk.md
  - proposals/BEP-1086/operations.md
  - proposals/BEP-1086/scoped-writes.md
generated:
  by: claude-code/opus-5.5
  at: 2026-12-13
updated:
  by: claude-code/sonnet-5.6
  at: 2027-01-02
status: draft
---

# store layout

> Layer figures: [implementation](../../docs/architecture/code/implementation.svg)

The store is split by the server that uses it. A package only the Manager api uses is under `store/api`, one only the Manager worker uses is under `store/worker`, and one both servers use is under `store/common`.

## Content of one package is in the document of that package

| Document | Content |
|---|---|
| [`api/pipeline`](api/pipeline/KNOWLEDGE.md) | How `store/api/pipeline` runs a read and a write of the API server. |
| [`api/search`](api/search/KNOWLEDGE.md) | What `store/api/search` asks of an entity store that declares its order and filter fields. |
| [`api/standard`](api/standard/KNOWLEDGE.md) | How `store/api/standard` runs the common operations of an entity. |
| [`api/deployment`](api/deployment/KNOWLEDGE.md) | The stores of a deployment and of a deployment group, on the API server and the worker. |
| [`api/resourcegroup`](api/resourcegroup/KNOWLEDGE.md) | The purge, update and search of a resource group. |
| [`api/appconfig`](api/appconfig/KNOWLEDGE.md) | The three entities of app config in one package. |
| [`api/errorlog`](api/errorlog/KNOWLEDGE.md) | The store of error logs. |
| [`api/containerregistry`](api/containerregistry/KNOWLEDGE.md) | The stores of a container registry server and its namespaces. |
| [`api/image`](api/image/KNOWLEDGE.md) | The writes of the images table. |
| [`api/recipe`](api/recipe/KNOWLEDGE.md) | The store of recipes and what a purge leaves of them. |
| [`api/user`](api/user/KNOWLEDGE.md) | The create and update of a user. |
| [`api/history`](api/history/KNOWLEDGE.md) | The history search of the API server. |
| [`api/sessiontemplate`](api/sessiontemplate/KNOWLEDGE.md) | The purge and update of a session template. |
| [`api/login`](api/login/KNOWLEDGE.md) | The login path and the record of failed logins. |
| [`api/artifactstorage`](api/artifactstorage/KNOWLEDGE.md) | The default mark of artifact storages. |
| [`api/authprovider`](api/authprovider/KNOWLEDGE.md) | The store of login method instances. |
| [`api/metricchart`](api/metricchart/KNOWLEDGE.md) | The locks of a metric chart write. |
| [`worker/domain`](worker/domain/KNOWLEDGE.md) | The worker store of the domain purge. |
| [`worker/agent`](worker/agent/KNOWLEDGE.md) | How a report of an execution environment changes agents. |
| [`worker/session`](worker/session/KNOWLEDGE.md) | The placement of sessions and the replica sessions of a deployment. |
| [`common/db`](common/db/KNOWLEDGE.md) | The error translation of `store/common/db`. |
| [`domain/errcode`](../domain/errcode/KNOWLEDGE.md) | The codes of `domain/errcode` a store answers with. |
| [`common/migrate`](common/migrate/KNOWLEDGE.md) | How `store/common/migrate` applies migrations and takes over a database of main. |
| [`common/runtimeobject`](common/runtimeobject/KNOWLEDGE.md) | The records of the external objects of a target. |
| [`common/devicecount`](common/devicecount/KNOWLEDGE.md) | The reading of the devices of agents. |
| [`common/ingressclaim`](common/ingressclaim/KNOWLEDGE.md) | The writes of ingresses and ingress frontends. |
| [`common/ingressaddress`](common/ingressaddress/KNOWLEDGE.md) | The reads of the addresses of ingress frontends. |
| [`common/ingressuse`](common/ingressuse/KNOWLEDGE.md) | The allowed use of the default ingress gateway group. |
| [`common/groupcluster`](common/groupcluster/KNOWLEDGE.md) | The cluster of a resource group and the placement it limits. |
| [`common/schema`](common/schema/KNOWLEDGE.md) | The column constants and the id types of the generated tables. |
| [`api/useridentity`](api/useridentity/KNOWLEDGE.md) | The store a login writes through. |
| [`api/ingressgatewaygroup`](api/ingressgatewaygroup/KNOWLEDGE.md) | The relations and the default of ingress gateway groups. |
| [`api/ingressgateway`](api/ingressgateway/KNOWLEDGE.md) | The locks of an ingress gateway write. |
| [`api/ingressfrontend`](api/ingressfrontend/KNOWLEDGE.md) | The reads of ingresses and the create for an app of a session. |
| [`api/entityshare`](api/entityshare/KNOWLEDGE.md) | The locks of an offer of a share. |
| [`api/entityext`](api/entityext/KNOWLEDGE.md) | The write of the enabled states of entity extensions. |
| [`api/clientipmasking`](api/clientipmasking/KNOWLEDGE.md) | The masking of the client address. |
| [`api/retentionpolicy`](api/retentionpolicy/KNOWLEDGE.md) | The stored form of a retention period. |
| [`api/entitylabel`](api/entitylabel/KNOWLEDGE.md) | The write of a label. |
| [`api/auditlog`](api/auditlog/KNOWLEDGE.md) | The read of the audit log. |
| [`api/metricpreset`](api/metricpreset/KNOWLEDGE.md) | The list of the presets under categories. |
| [`api/executionenvironment`](api/executionenvironment/KNOWLEDGE.md) | The column types of the execution environment. |
| [`api/network`](api/network/KNOWLEDGE.md) | The columns of a network. |
| [`api/devicemodel`](api/devicemodel/KNOWLEDGE.md) | The references to a device model. |
| [`api/session`](api/session/KNOWLEDGE.md) | The create, reads and app requests of sessions on the API server. |
| [`worker/storageproxy`](worker/storageproxy/KNOWLEDGE.md) | The worker store of the Storage Proxy. |
| [`worker/vfolder`](worker/vfolder/KNOWLEDGE.md) | The user directories of vfolders. |
| [`domain/artifact`](../domain/artifact/KNOWLEDGE.md) | The import of an artifact revision and of a model. |
| [`worker/periodic/gatewayauth`](../worker/periodic/gatewayauth/KNOWLEDGE.md) | The ext_authz settings of Gateways. |

## The three parts do not import each other

![store packages](docs/layers.svg)

| Path | Package | Used by |
|---|---|---|
| `store/api/<entity>` | Entity store, one package per entity | `manager/app` |
| `store/api/standard` | Common implementation of the BEP-1086 standard operations | `store/api/<entity>` |
| `store/api/pipeline` | Read and write middleware (`ReadUnder` runs `ReadScopeEach`, `ReadReadable` reads the rows the caller may read, `ReadNestedReadable` reads under a parent with the READ of each row as a condition, `Authorize` decides a query of an outside store, a metric query, and reads what it needs in the same transaction); `checktx.With` makes a read build and check its input without a database, up to the first search statement of a request. The gate of a `LoginSessionOnly` or `OwnRowsOnly` writer also checks the authentication method or the owner of the row. It reads the method from `requestctx.Actor.Method` | `standard`, `store/api/<entity>` |
| `store/api/search` | Search by condition, aggregate. Conditions such as `Int`, `Numeric`, `ArrayAny`, `NotOrNull`, `IntNullable`, `NumericNullable`, `TimeNullable` (`Int`, `Numeric`, `Time` for a nullable column: a not operator matches the NULL rows); a scope is a column or `ScopeLinks` through another table; aggregate groups such as `BoolGroup`. A relation filter (`query.Relation`: `some`, `every`, `none`, `exists`) is a `search.Relation` registered from `Link`s, for a to-many relation, a two-step relation, a to-one relation and a path through one table twice (each link has its own table alias), instead of a conversion copied into each store. `WithDefault` adds a default condition on the related rows of each of `some`, `every`, `none` (by that mode's filter) and `exists`. `Match` is not used on an enum column, and a nullable column takes `MatchNullable`. A string column of rows a row may reach several of takes `MatchReached`: a not operator is the negation of its positive twin over all of them, unlike `ArrayAny`. A relation to rows the parent does not own is limited to the readable ids with `Link.Where` in a scoped search and in a search decided by the READ of one parent that reads with `searcher.Global`; a search that needs the global READ is not limited. A store that wraps the condition of a related row in `Reach` wraps only one that is not `Cond.IsZero`, so an empty condition under `OR` or `NOT` stays rejected | `standard`, `store/api/<entity>` |
| `store/api/pipeline` `ReadStream`, `store/api/search` `GlobalStream`, `ScopedStream` and `standard.GlobalExport` | The CSV export of a search: the gate of the matching search, a count and a page-less iteration (the stream builds its statement under the same `checktx.Reached` mark as the search), and one audit entry (the only audit entry a read records) after the rows are sent and flushed, where only the commit and the audit entry run beyond the time limit of the export (`internal/KNOWLEDGE.md`) | `store/api/<entity>` |
| `store/api/rbac`, `audit`, `writepos` | Gate, audit record, write position | `pipeline` |
| `store/api/entityext` | Enabled states of the entity extensions, their NOTIFY and reload | `manager/app` |
| `store/api/datasource`, `store/worker/datasource` | Data sources (`data_sources`). The API server store runs the management operations (create, get, search, update, purge) and the link and unlink of agents with the gate and the audit record. A data source has no permission type, so a write passes for a superadmin and a read for a superadmin and a monitor. `EnsureDefault` and `Default` of the default data source have no gate and no audit record: the API server store runs them as `pipeline.ReadPublic` and `WriteAsWorker`, the worker store on the pool. `NodeLinks` of the worker store reads the data source of each node of an execution environment with its secret | `manager/app`, `worker/app` |
| `store/worker/<entity>` | Worker store | `worker/app` |
| `store/worker/lease`, `listen`, `history` | Lease, wake-up notification receiver and failure records shared by the worker. `Options.Validate` of `listen` runs the checks of `New`, for `worker/app` to check its settings | `worker/app` |
| `store/common/row` | Create and purge statements (with the graph) | Both servers |
| `store/common/graph`, `history`, `wakeup` | Permission graph, transition records, wakeup | Both servers |
| `store/common/readable` | The SQL condition that filters rows by a permission bit of a user, and the read of the ids a user holds | `store/api/rbac`, `store/worker/revisioncontent` |
| `store/common/db`, `schema`, `migrate` | Pool, transaction, LSN, error translation, tables, migrations | Both servers |
| `store/common/secretcol` | Encrypt and decrypt a `secret` column with `domain/secret` (the stored form of BEP-1065). `Config` is the `secret-encryption` config and builds the pool; `secretcol/secretfile` reads it from its file. `NewRowBound` puts the row id in the associated data (`<table>.<column>#<row id>`) of the login secrets (`user_identities.refresh_token`, `login_sessions.id_token`, `login_challenges.carry`), so a value copied to another row does not decrypt (`user_identities.refresh_token` is replaced only when the stored value is the one that was read) | `store/api/<entity>` |

- depguard denies imports between `store/api` and `store/worker`, and imports from `store/common` upward.
- `api` and `worker` are the component names of BEP-1084 (Manager api, Manager worker).
- A worker store uses its own sqlc queries. It calls `store/common` for the create, purge, graph and transition records both servers must write the same way. A purge that deletes child rows takes the ids with `DELETE ... RETURNING` and calls `Teardown` for each.

## common holds the writes both servers make the same way and the DB base

| Package | Does | api | worker |
|---|---|---|---|
| `row` | Create and purge statements. Writes the row, the graph node and the preset roles at once | Create, relation link, unlink | Purge |
| `graph` | Writes the nodes and relations of the permission graph (`Provision`, `ProvisionPresetRole` for a preset whose scope type is not the type of the scope, `Teardown`, `Govern`, `Share`) | Relation changes | Teardown of a purge |
| `history` | Writes transition records. A repeated failure raises `attempts` of the last failure row of its phase after the last state change of the target | Desired state request, soft delete, restore | Transition success, failure |
| `wakeup` | NOTIFY of the entity type after a write | Sends (after the commit, on its own connection) | Receives on the LISTEN connection |
| `db` | Pool, transaction, standby choice, LISTEN connection, error translation | All | All but the standby choice |
| `schema` | Generated tables, column types | All | All |
| `sql` | The generation line of the `queries.sql` of every store and the sqlc check tests | None | None |
| `plan` | Reads the result of `EXPLAIN (FORMAT JSON)`. The Seq Scan check uses it | None | None |

- `row`, `graph`, `history`, `runtimeobject`, `devicecount`, `replicaallocation`, `ingressclaim` and `ingressaddress` run in the transaction of the caller. They do not open a transaction. `worker/volumeusage` creates and deletes the runtime object of a usage computation in the transaction that records the computation. `wakeup` sends after the commit, on its own connection of the primary pool.
- The API server (`internal/api`, `internal/manager`, `internal/store/api`) reaches the database only through `pipeline`. Elsewhere, forbidigo rejects `pgx.BeginFunc`, `pgx.BeginTxFunc` and the `pgxpool.Pool` methods that begin a transaction or run a query. The singleton load at startup, the write position read and the record after a commit, the wakeup sender and the sender of the entity extension states (a `wakeup.Notifier` of the channel `entity_extensions`) are exceptions that run sqlc queries on the pool. Test files and test support packages (a directory ending in `test`) are out of the rule. An API server store (`internal/store/api`) outside `pipeline` takes no pool from `db.Pools` (forbidigo `db.Pools.Primary`, `Standby`, `Pick`): a read with no gate is `pipeline.ReadPublic` and a write with no acting user is `pipeline.WriteAsWorker`, the load of the entity extension states (`entityextstore.Store.Reload`) included. A store function that calls either of the two is listed with its reason in the list of the `bai` analyzer `ungatedentry`.
- `users.email_ownership_verified` tells whether the user owns its email address; `users.email_verified` is what `MayLogin` reads. A first login of the policy `create` stores what the IdP said, a later login and a link set it when the IdP verifies the address of the account, a change of the address by a superadmin sets it, and a change by another administrator clears it, the letter case aside. A user a superadmin creates has it true and one another administrator creates has it false; only a superadmin sets it with `emailOwnershipVerified` of `createUser` and `updateUser`. A link by email of an account that is not verified is rejected when the account has an external identity, and otherwise removes the password, the TOTP key, the SSH keys, the sessions and the tokens as it sets the value. The accept and the reject of a share offered to an email address require both columns.
- Inside common, only `row` calls `graph`.
- A job of the worker does not read `leases` itself. It checks its lease right before a write it cannot undo with `Held` of `store/worker/lease`, which reads no term.
- The default order of a search is `created_at DESC`. An entity whose order a person sets with a `rank` column (metric chart, deployment revision preset, runtime variant preset), and the list of metric presets under a category, default to `rank ASC`, since that order is what the column is for.
- A write that must not race a change of another row reads that row with `FOR KEY SHARE` (the `virtual_entities` node of a label target) or `FOR UPDATE` (the metric preset row before its target type and labels are checked).
- A create of a model-store project reads its domain row `FOR NO KEY UPDATE` and a user create reads it `FOR SHARE` before it reads the model-store projects, so neither misses the other. The lock does not block the `FOR KEY SHARE` of a foreign key check.
- A bulk get whose ids all have no owner answers a Forbidden failure per id and does not call `ReadBulk`, which rejects an empty item list. The store test of each entity with a served order calls `searchtest.CheckOrderIndexes` for the whole order map, with no order left out. The check sees only a Seq Scan; `0057_order_indexes.sql` gives each order field that had no index a `(column, id)` index, and a nullable column that sorts NULL last in both directions also `(column DESC NULLS LAST, id DESC)`.
- A table that only links two entities has both ids as its primary key and no `id` column (`image_resource_limits`, `agent_deployment_relations`).
- A request the worker sends to an outside runtime is stored as a request row with one `status` (`pending`, `succeeded`, `failed`), as `notification_deliveries` and `agent_image_purges` are. The API server inserts the pending row and the worker ends it once (`WHERE status = 'pending'`). A worker with no outside runtime ends the `agent_image_purges` requests as failed.

## pipeline runs steps before and after the body

The steps and the requirements are in the [pipeline document](api/pipeline/KNOWLEDGE.md). Background that spans several packages of the API server store is in the [store/api document](api/KNOWLEDGE.md).

## The condition of the readable sessions and ingresses

- A list statement that filters sessions by the READ of the caller takes `search.ReadableSession` (`rbacstore.ReadableSQL`). A caller that reads every session (`Gate.Unrestricted`) takes no condition.
- A `SelfOnly` operation is narrowed in the gate to the acting user and a superadmin, on the user itself or on the owner of a field. It has no list condition.
- A list of ingresses or of their fields filtered by the READ of the caller takes `search.ReadableEntity` (`pipeline.ReadNestedReadable`). It reads no ingress id first. The ingresses a project owns are `search.OwnedBy`, which leaves out those shared with it.
- The permission rule is in two places, `SelectGrantedBits` and `ReadableSQL` (`store/api/rbac/readable.go`), because an sqlc query cannot be a condition of the search frame. Change both together: `TestReaderOwned` compares them on every case.

## The API calls a store through capability bundles

![interfaces and implementations](docs/implementations.svg)

`domain/capability` groups the operations provided together into one interface. An operation that names its target by id has its single form and its Partial form in the same bundle. The operations on every row (Global) and the operations within scopes (Scoped) are separate bundles.

| Bundle | Methods |
|---|---|
| `Getter` | `Get`, `BulkGet` |
| `Creator` | `Create` |
| `Updater` | `Update`, `PartialBulkUpdate` |
| `SoftDeleter` | `SoftDelete`, `Restore`, `PartialBulkSoftDelete`, `PartialBulkRestore` |
| `Purger` | `Purge`, `PartialBulkPurge` |
| `Linker` | `Link`, `Unlink`, `BulkGet`, `PartialBulkLink`, `PartialBulkUnlink` |
| `GlobalOffsetSearcher` | `GlobalSearch` |
| `ScopedOffsetSearcher` | `ScopedSearch` |
| `GlobalCursorSearcher` | `GlobalCursorSearch` |
| `ScopedCursorSearcher` | `ScopedCursorSearch` |
| `GlobalAggregator` | `GlobalAggregate` |
| `ScopedAggregator` | `ScopedAggregate` |
| `ExtensionSwitcher` | `ListExtensions`, `EnableExtension`, `DisableExtension` |

```go
type GlobalOffsetSearcher[In query.OffsetInput, T any] interface {
	GlobalSearch(ctx context.Context, in In) (query.Result[T], error)
}

type ScopedOffsetSearcher[S query.Scope, In query.OffsetInput, T any] interface {
	ScopedSearch(ctx context.Context, scopes []S, in In) (query.Result[T], error)
}
```

- A scoped operation takes the list of scopes as its own argument, and a global operation takes none. The global and the scoped operations take the same input struct.
- The input types are constrained by the interfaces of `query` (`OffsetInput`, `CursorInput`), and the scope type by `query.Scope` (`Runtime()`). A scoped operation builds the `ScopeRequirement` from the list of scopes, and `pipeline` rejects an empty list. standard has no scoped operation yet.
- A dangling field takes the ids of its owning entities as the scopes and checks READ on those entities. It has no permission type (`session_read_test.go` of `store/api/history` and `store/api/auditlog`, `store/common/migrate/dangling_field_permissions_test.go`, `full_apply_test.go`).
- The interface of `api/<entity>api` embeds only the bundles the entity provides, and the assignment in `manager/app` checks it at compile time.
- Each relation has its own store. The entity store returns the relation store (`domainstore.Store.Registries`), and the relation store implements `Linker` and the searches of the relation. The API takes the interfaces of the entity and of the relation apart (`domainapi.Stores`).

## An entity implements one set of row interfaces

| Package | Interfaces | Called by |
|---|---|---|
| `store/api/standard` | `Rows` (read by id), `Lifetime` (soft delete, restore, purge request), `Edit` (update), `Searchable` (search spec, input → condition), `PublicSearchable` (the search of a catalog open to everyone) | The common operations of standard |
| `store/api/search` | `Scanner` (row → value), `ParentKey` (the parent of a row of a partitioned search) | `Searcher`, `Partitioned` |
| `store/common/row` | `EntityCreator`, `EntityWithRolesCreator`, `FieldCreator`, `DanglingFieldCreator`, `RelationCreator`, `RelationPurger`, `Purger`, `Guard`, `Precondition`, `Conflict` | entity store (api, Create), worker store |

```go
func (s *Store) SoftDelete(ctx context.Context, id entity.DomainID) (domain.Domain, error) {
	return standard.SoftDelete(ctx, s.std, s.rows, id)
}
```

- A public method of an entity store is one line that calls standard. Create and the aggregate still call `pipeline` and `row` from the entity store.
- `row.Update` returns `Updated[T]{Value, Change}`, and `Change` is one of `Changed`, `Unchanged` and `Missing`.
- Entity implementations live only in `store/api/<entity>` and `store/worker/<entity>`.
- The global search of an entity that has a child table read with each row (`image_resource_limits`) is a `Searchable` with a `Filler`, run through standard. A search that is not global (scope, public, list under a parent) has no counterpart in standard, so it is a `pipeline` read type that fills the child rows of a page with one more statement.
- A create of a child row whose parent has a state (a container registry namespace under a server) reads the parent under a share lock in a `row.Precondition`: a missing parent is not found, and one whose purge is requested or under way is a conflict.
- A check that needs a value of another row (the type of the server for a namespace) runs in the `row.Precondition` of the create, and in `Update` of the `row.Updater` for an update, which reads that row in the same transaction.
- The default search of an entity with a purge request (`state = ready` when the filter names no state) still returns a row whose `desired_state` is `purged` and whose `state` is `ready`. It drops out of the result when the worker sets `purging`.
- A user or a project that is not stateless is deleted and purged by the worker, like a domain. A delete of a personal project and a purge request of a personal project that has an owner are conflicts the update statement rejects. The user store takes a `user.PasswordHasher` in `Deps` (`PBKDF2Hasher`: `pbkdf2_sha256$<rounds>$<salt>$<hash>`, 600000 rounds, 32-byte salt, hex, as the Python manager) and writes `users.password` NULL for a create with no password. A user create also inserts the personal project of the user (`project.PersonalName`, the default policies of a project) in the same transaction.
- A store package uses no function-typed field, function argument or function literal. The only exception is an argument of a function outside this module (`pgx.BeginFunc`, `pgx.CollectRows`).
- An empty `AND`, `OR` or `NOT` list of a filter sets no condition: the conversion and the store both skip it. An empty filter on an integer column (`rank: {}`, `requestStatus: {}`) is `InvalidInput`.
- An integer input (`rank`, `requestStatus`) is range checked to 32 bits by the API conversion layer (`appconfigapi.Rank`, `errorlogapi.RequestStatus`) before it reaches a store; a value outside is `InvalidInput`.
- The scoped searches of the fragment and the error log call `pipeline.Read` directly because `standard` has no scoped search. The global search is `standard.GlobalSearch`, and the fragment fills the name of its definition through `Filler`. The scoped search of the fragment builds its scope condition and its scope type condition from the `Granted.Scopes` the gate passed. The requirement of the error log (`FieldRequirement`) puts no scope in `Granted`, so the owner named in the requirement is the condition of its search. The `BulkGet` of the error log (the GraphQL node loader) finds the owner user of each log in the transaction with `BulkFieldOwners` and asks the gate for its READ; a missing id has the zero `RuntimeID` as its owner, and a log with no owner user is its own owner (the field type of the error log).
- A table with revision numbers (auto generated file, bootstrap script) takes the number as `COALESCE(MAX(revision_number), 0) + 1` after it locks the file row, and a revision is never updated.

## The worker records transitions too

| Worker operation | Record |
|---|---|
| Purge succeeds | lifecycle, success, actor worker |
| Purge fails | lifecycle, failure, `phase`, `error_code`, `message`. When the last row of the same target and phase after the last state change is a failure with the same state and error_code, `attempts` is raised. A failure of an attempt has `from_state` equal to `to_state`; a transition that moved with a failure result is a state row with the result failure |

- The worker calls `common/history.Writer.Record` once in the same transaction as its conditional update or delete, and writes the successes and the failures of the batch together. Whatever the number of targets, the successes are one statement and the failures three (the lock of the latest rows, the raise of `attempts`, the new rows). A target appears once in one call.
- The retry count and the time of the next attempt are read from `attempts` and `updated_at` of the last failure row of the phase after the last state change. There is no separate retry table.
- A worker store does not decide. The Steps that decide the result are in `worker/machines/<entity>`.
- A transition that removes the row locks the rows of the batch, reads the children again in the next statement and deletes each remaining row with `common/row.Purge`. A child committed while it waited for the lock is visible in the new snapshot of the next statement; read in the same statement it would not be, and a cascade could delete it with the row.
- The Step decides the failure content of each fact and passes it to the store operation, and the store writes it for the rows it could not move. `from_state` and `to_state` of a failure row are both the state when the transition was tried. For a row that waits, such as for its children, it writes nothing, since the wait is not a failure (the Step result `Wait`).
- Only when a Step did not commit (an error, a panic) or returned a wrong result does the Reconciler record the failures of the batch through `store/worker/history` at once, in a separate transaction. It passes `domain/worker.FailureRecord` (the target and the failure), and the record has no condition.
- A write of a worker store does not check the lease term, except two that read the lease row `FOR SHARE` in their transaction. `ReportFromEnvironment` of `store/worker/agent` rejects a write under another term or holder. `RecordObservation` of `store/worker/deployment` leaves out the ready replicas of a report under another term or holder. These two are the reads of the `leases` table outside `store/worker/lease`. `agents.execution_environment_id` is `ON DELETE RESTRICT`: an environment that an agent names cannot be purged. `DeleteRemovedEnvironmentLeases` of `store/worker/lease` parses the environment id out of the lease name, so that its `NOT EXISTS` uses the primary key of `execution_environments`; the prefix match on the lease name scans `leases`, which the query marks with `@sqlc-vet-disable`.
- A forced move locks the agent and then the sessions, a placement the sessions and then the agent, so the two can deadlock on a pending session that designates the agent. When the database ends the move, its transaction runs again (the pipeline section) and succeeds after the placement; when it ends the placement, the placement runs again next cycle.
- The entry point (the API authentication middleware, the worker) puts the actor in the context, and history reads it from there. A context with no actor is an error.
- The actor holds the requester and the user the request runs as; they differ for a request with `X-BackendAI-Act-As` (`api/middleware.ActAs`). History records the requester, and the gate decides for the user it runs as. The update of a user rejects a password on such a request.
- A user and a project have an owner: the purge of the domain (and of the owner of a personal project, the user) writes `desired_state` `purged` to a child in `ready` or `deleted`. The Machine moves a `ready` child with the Step `begin_purge` from `ready` (`lifecycle.OwnedTransitions`), which also sets `deleted_at`. The Action `request_children` of the domain and of the user writes that request, with a `desired_state` history row for each child, while the purge waits for the children it names (`WithChildren`). The Action `request_children` of the project asks its deployment groups, deployments and sessions to terminate (`desired_state` `terminated`) and its networks and vfolders to purge, with the same history rows, and deletes its model cards. `request_children` wakes the Machine of the requested child type through `wakeup.Notifier` after the commit (the loop of a Machine wakes its own type only).
- A purge deletes the children it owns: the session groups, session templates, recipes, vfolder auto mounts and auto generated files of the user or the project, each with its node (`graph.Teardown`), and the app config fragments of a user (the foreign key to `virtual_entities` is not CASCADE), its keypairs and its error logs. The bootstrap scripts go with the row by foreign key. `WithChildren` names the children another entity purges (deployments, sessions, vfolders, model cards, networks, the personal project) and a user or a project whose session group a replica group of another deployment names (`replica_groups.session_group_id` is RESTRICT).
- `users.resource_policy` and `projects.resource_policy` are the name columns of main. `0054_nullable_legacy_policy_columns.sql` makes them nullable, so the v2 stores do not fill them (`users.sudo_session_enabled`, `projects.total_resource_slots` and `projects.allowed_vfolder_hosts` are filled with constants). The last migration of the policy area drops the two columns.
- A worker store write that must not roll back the rest of a batch when one row fails or is rejected (the write of an artifact revision, the creation of a replica and its session, the report of an artifact registry scan, the reservation and move of a session) runs in a savepoint. The row that failed is rolled back, its failure goes to the parent or to a failure row, and the rest commits.
- [BEP-1110](../../proposals/BEP-1110-v2-runtime-interface.md) replaces the replica session with a Pod of a Deployment. This document describes the current code.
