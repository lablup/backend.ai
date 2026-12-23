---
name: store-layout
type: design-rationale
description: The store layout (api, worker, common), the pipeline steps, the capability bundles, the row interfaces of standard, common/row and where implementations live
scope: internal/store
keywords: [store/api, store/worker, store/common, pipeline, standard, capability, row, search, history, purge, stateless entity, row.Conflict, resource group, session template, sqlc-vet-disable]
sources:
  - internal/store/api/audit
  - internal/store/api/entityext
  - internal/store/api/history
  - internal/store/api/pipeline
  - internal/store/api/rbac
  - internal/store/api/search
  - internal/store/api/standard
  - internal/store/api/writepos
  - internal/store/common
  - internal/store/worker/history
  - internal/store/worker/lease
  - internal/store/worker/listen
  - internal/domain/capability
  - internal/domain/errcode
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
  at: 2026-12-23
status: draft
---

# store layout

The store is split by the server that uses it. A package only the Manager api uses is under `store/api`, one only the Manager worker uses is under `store/worker`, and one both servers use is under `store/common`.

## The three parts do not import each other

![store packages](docs/layers.svg)

| Path | Package | Used by |
|---|---|---|
| `store/api/<entity>` | Entity store, one package per entity | `manager/app` |
| `store/api/standard` | Common implementation of the BEP-1086 standard operations | `store/api/<entity>` |
| `store/api/pipeline` | Read and write middleware (`ReadUnder` runs `ReadScopeEach`, `ReadReadable` reads the rows the caller may read); `checktx.With` makes a read build and check its input without a database, up to the first search statement of a request | `standard`, `store/api/<entity>` |
| `store/api/search` | Search by condition, aggregate. Conditions such as `Int`, `Numeric`, `ArrayAny`, `NotOrNull`, `IntNullable`, `NumericNullable`, `TimeNullable` (`Int`, `Numeric`, `Time` for a nullable column: a not operator matches the NULL rows); a scope is a column or `ScopeLinks` through another table; aggregate groups such as `BoolGroup`. A relation filter (`query.Relation`: `some`, `every`, `none`, `exists`) is a `search.Relation` registered from `Link`s, for a to-many relation, a two-step relation, a to-one relation and a path through one table twice (each link has its own table alias), instead of a conversion copied into each store. `WithDefault` adds a default condition on the related rows of each of `some`, `every`, `none` (by that mode's filter) and `exists`. `Match` is not used on an enum column, and a nullable column takes `MatchNullable`. A relation to rows the parent does not own is limited to the readable ids with `Link.Where` in a scoped search and in a search decided by the READ of one parent that reads with `searcher.Global`; a search that needs the global READ is not limited. A store that wraps the condition of a related row in `Reach` wraps only one that is not `Cond.IsZero`, so an empty condition under `OR` or `NOT` stays rejected | `standard`, `store/api/<entity>` |
| `store/api/pipeline` `ReadStream`, `store/api/search` `GlobalStream`, `ScopedStream` and `standard.GlobalExport` | The CSV export of a search: the gate of the matching search, a count and a page-less iteration (the stream builds its statement under the same `checktx.Reached` mark as the search), and one audit entry (the only audit entry a read records) after the rows are sent and flushed, where only the commit and the audit entry run beyond the time limit of the export (`internal/KNOWLEDGE.md`) | `store/api/<entity>` |
| `store/api/rbac`, `audit`, `writepos` | Gate, audit record, write position | `pipeline` |
| `store/api/entityext` | Enabled states of the entity extensions, their NOTIFY and reload | `manager/app` |
| `store/api/datasource`, `store/worker/datasource` | Data sources (`data_sources`). The API server store runs the management operations (create, get, search, update, purge) and the link and unlink of agents with the gate and the audit record. A data source has no permission type, so a write passes for a superadmin and a read for a superadmin and a monitor. `EnsureDefault` and `Default` of the default data source have no gate and no audit record: the API server store runs them as `pipeline.ReadPublic` and `WriteAsWorker`, the worker store on the pool | `manager/app`, `worker/app` |
| `store/worker/<entity>` | Worker store | `worker/app` |
| `store/worker/lease`, `listen`, `history` | Lease, wake-up notification receiver and failure records shared by the worker. `Options.Validate` of `listen` runs the checks of `New`, for `worker/app` to check its settings | `worker/app` |
| `store/common/row` | Create and purge statements (with the graph) | Both servers |
| `store/common/graph`, `history`, `wakeup` | Permission graph, transition records, wakeup | Both servers |
| `store/common/db`, `schema`, `migrate` | Pool, transaction, LSN, error translation, tables, migrations | Both servers |
| `store/common/secretcol` | Encrypt and decrypt a `secret` column with `domain/secret` (the stored form of BEP-1065). `Config` reads the `secret-encryption` config file and builds the pool. `NewRowBound` puts the row id in the associated data (`<table>.<column>#<row id>`) of the login secrets (`user_identities.refresh_token`, `login_sessions.id_token`, `login_challenges.carry`), so a value copied to another row does not decrypt (`user_identities.refresh_token` is replaced only when the stored value is the one that was read) | `store/api/<entity>` |

- depguard denies imports between `store/api` and `store/worker`, and imports from `store/common` upward.
- `api` and `worker` are the component names of BEP-1084 (Manager api, Manager worker).
- A worker store uses its own sqlc queries. It calls `store/common` for the create, purge, graph and transition records both servers must write the same way. A purge that deletes child rows takes the ids with `DELETE ... RETURNING` and calls `Teardown` for each.

## common holds the writes both servers make the same way and the DB base

| Package | Does | api | worker |
|---|---|---|---|
| `row` | Create and purge statements. Writes the row, the graph node and the preset roles at once | Create, relation link, unlink | Purge |
| `graph` | Writes the nodes and relations of the permission graph (`Provision`, `ProvisionPresetRole` for a preset whose scope type is not the type of the scope, `Teardown`, `Govern`, `Share`) | Relation changes | Teardown of a purge |
| `history` | Writes transition records. A repeated failure raises `attempts` of the last failure row of its phase after the last state change of the target | Desired state request, soft delete, restore | Transition success, failure |
| `runtimeobject` | Registers an external object of a target, records a report (latest values only when `observed_at` is newer, a history row only when the state changes), reads by target, deletes on purge | Records a report, registers the first report of an object | Registers, records a report (the comparison of missed reports), reads, purges |
| `wakeup` | NOTIFY of the entity type after a write | Sends (after the commit, on its own connection) | Receives on the LISTEN connection |
| `db` | Pool, transaction, standby choice, LISTEN connection, error translation | All | All but the standby choice |
| `schema` | Generated tables, column types | All | All |
| `migrate` | Apply migrations (`Up`, `UpFS` for a set of files, used by the tests and `dbtest`) and their status. `UpApplied` returns the applied file names and holds a session advisory lock and waits for it up to `lockWait`. `dbtest` and `manager migrate up` call it (`manager migrate up` over the direct connection of `db.Config.DirectConnConfig`, not through a pooler). A test of a migration picks the files by name, not by number. A test that counts graph rows deletes every `virtual_entities` row the migrations insert first (the edges go by FK) | None | None |
| `sql` | The generation line of the `queries.sql` of every store and the sqlc check tests | None | None |
| `plan` | Reads the result of `EXPLAIN (FORMAT JSON)`. The Seq Scan check uses it | None | None |

- `row`, `graph`, `history` and `runtimeobject` run in the transaction of the caller. They do not open a transaction. `wakeup` sends after the commit, on its own connection of the primary pool.
- The API server (`internal/api`, `internal/manager`, `internal/store/api`) reaches the database only through `pipeline`. Elsewhere, forbidigo rejects `pgx.BeginFunc`, `pgx.BeginTxFunc` and the `pgxpool.Pool` methods that begin a transaction or run a query. The singleton load at startup, the write position read and the record after a commit, the wakeup sender, and the load of the entity extension states (`entityextstore.Store.Reload`, at startup and on the listener loop, each bounded by a timeout) with its sender (a `wakeup.Notifier` of the channel `entity_extensions`) are exceptions that run sqlc queries on the pool.
- A write with no acting user whose caller proves itself in the body (the secret of a webhook, or the access to the database for `manager seed apply` and `manager token issue`) runs with `pipeline.WriteAsWorker`. It has no gate decision and no audit entry, its actor is the worker, and the history rows are the trace. The proof is read first with `pipeline.ReadPublic` and only a match writes. A manager command has no proof to read first: its access to the database is the proof.
- A login (`useridentity`: a link of an external identity, the creation of a user at a first login) runs with `pipeline.WriteAsLogin`. The login method plugin verified the identity, so there is no gate decision. The actor is the worker, the pipeline (steps position, tx, body, audit) writes an audit entry for the creation, the link and each membership the sync added or removed (requester and acted-as user are the user of the login) in the same transaction, and after the commit it records the write position of the user and the permission position when the membership sync changed the permission graph. The store writes no audit entry itself. An error rolls everything back, so a login that must commit although it fails returns the failure as a value. A store query that compares the email in lower case uses `ix_users_lower_email`; `uq_users_email` is on the exact value, so a lookup by the lower case email reads two rows at most and treats more than one as ambiguous (`ErrConflict`). The login name lookup picks the user with `login.PickUser` (the exact email, the exact username, then the one user of the lower case email) and treats an ambiguous name as no user, the same answer as an unknown name, so a name does not tell which users exist. A writer of an operation the user does for itself (the TOTP key) implements `pipeline.OwnActor`: the gate step rejects a request that acts as another user with Forbidden and a `denied` audit entry before it decides the requirement. A store that tells a rejection of the input from a failure of the server asks `errcode.IsRejection` and `errcode.IsConflict`; `db.UniqueViolated` reads the driver error only.
- Inside common, only `row` calls `graph`.
- The column constants of `schema` and the id types of sqlc come from the migrations. The primary key of an entity table is the UUID `id` (except the three policy tables), and a foreign key column that refers to that id has the same entity type (`sqlc.yaml`).
- `runtime_objects` and `runtime_observations` hold the observations of the external execution environments (BEP-1087). `runtime_observations` refers by the composite foreign key `(runtime_object_id, target_type, target_id)`, so a row points only at a `runtime_objects` row of the same target.
- A database built by alembic and one built from `0001_initial_schema.sql` differ in constraints and indexes, and the former has the column `endpoints.scaling_group`. `migrations/0012_align_alembic_names.sql` aligns them and drops that column.
- A migration that writes a runtime object with an observed state writes its observed time too (BEP-1087: both are NULL before the first report).
- `entity_labels` has no foreign key to the graph node. A migration that deletes an entity deletes its labels and those of the roles and shares that go with it, before it deletes the node. A migration deletes a label that has no node and reports the count in a `NOTICE`.
- A migration that changes a column drops the partial unique index whose predicate reads it first: the index checks the rows while the UPDATE runs.
- `object_storage` and `vfs_storage` are one entity type, `artifact_storage`. A vfolder is owned by a project and has its location by the id of a storage volume (`migrations/AGENTS.md`).
- The migration `0074_storage_graph.sql` fills the edges by which the storage group owns and governs an existing storage volume (`migrations/AGENTS.md`).
- The migration `0077_permission_types.sql` deletes the `permissions` and `role_permission_presets` rows of the pairs that left the permission matrix, and a database it applies to has none of those pairs (`migrations/AGENTS.md`).
- The migration `0078_scope_admin.sql` deletes the `scope_admin` rows of main that are not UPDATE in a domain or a project (`permissions` and `role_permission_presets`) and adds `scope_admin` UPDATE to the presets `domain_admin` and `project_admin` (scope id NULL) and to the roles made from them (`migrations/AGENTS.md`).
- A migration test that inserts a role adds the `virtual_entities` row of its scope first: `fk_roles_scope_virtual_entities` is checked at each commit of the test connection.
- The enable and the disable of an entity extension are a `pipeline.Write` with `rbac.SuperadminRequirement`: `entity_extension` is not a permission type, so no role holds a bit on it. The list of the disabled ones is a global operation that a monitor passes too (`internal/domain/entityext/operations.go`).
- The migration `0079_admin_role_deprecation.sql` changes an admin user to `user` and gives it the role of the preset `domain_admin` in its domain, and makes that role from the preset when the domain of a ready admin user has none, and stops when the preset or the graph node of the domain is missing or the role is deleted, which it does not restore (the stop message names the ways to pass: restore the role, set the listed users to `user`, add the graph node, or seed the preset; `migrations/AGENTS.md`).
- A container registry row of main is a namespace row of v2 and keeps its id. The server and the credential are new rows with new ids, and their permission graph nodes are made by the migration (`container_registry_split.sql`). The keys of the object storages and the tokens and keys of the Hugging Face and Reservoir registries are `credentials` rows too (`artifact_credentials.sql`). A login or key over the 8192 bytes of the credential settings stops the migration with the name of the registry or storage and without the value. An ecr row with both a password and AWS keys gets a basic and an aws_key credential; a `type` that main does not have stops the migration. An image in PURGING or PURGE_ERROR becomes state purging with desired state purged.
- An empty database has the nodes the migrations insert (the `global` entities, the default `scheduling_profile`, the `resource_slot_type` rows). The `row` and `graph` tests delete every `virtual_entities` row first and count only what they write. A store test counts or leaves out the types it names (`store/api/domain/transaction_test.go`). A test of the migrations reads the edges through `graph`.
- The test of the `metric_preset_catalog` migration checks that the templates of the seeds before 0086 (`internal/service/metricpreset/testdata/before_0086`) turn into those of the seeds now, that a template that may not be PromQL, or may not mean the same, is named in a `NOTICE`, and that the permission rows of other entities stay. A selector with no metric name is reported only when none of its matchers leaves out the empty string; syntax the migration does not read is reported. `${{group_by}}` outside a `by` clause (`without`, `on`, `ignoring`, `group_left`) is reported, since its list is left empty. A service test compares, with the same files, the meaning of the query that goes to the metric store.
- A column that holds an entity id takes the Go type `entity.<Name>ID` in `schema/tables.go`, from the overrides of `sqlc.yaml`. A nullable column takes a pointer to it (`artifact_revisions.import_credential_id`).
- The column overrides of `sqlc.yaml` are in the top-level `overrides.go.overrides`. In the shared settings each entry expands the whole list again and passes the YAML alias limit of sqlc.
- The default order of a search is `created_at DESC`. An entity whose order a person sets with a `rank` column (metric chart, deployment revision preset, runtime variant preset), and the list of metric presets under a category, default to `rank ASC`, since that order is what the column is for.
- `deployment_revisions.runtime_variant_id` is NULL for the revision of a deployment that names no model.
- The READ of the credential an artifact revision import names (`import_credential_id`) is checked when the import is requested only. Later a user may lose the READ and the import still pulls with it. A foreign key (ON DELETE RESTRICT) and the credential purge keep the credential while a revision names it.
- The import of one model (`importArtifactModel`) is a scan row that names the one model and holds the credential (`artifact_registry_scans.credential_id`), the import mark and the target vfolder. The gate is the READ of the registry, the READ of the credential and, for a vfolder, its UPDATE; no permission of the artifact is asked, because the worker makes it. `finish_scan` of the worker writes `desired_state=available` and `import_credential_id` in the same transaction when the revision is scanned and has no request, and keeps `artifact_revision_id` on the scan. The revision is picked by `artifactregistry.PickModelRevision`, the import is decided by `artifactrevision.CheckImportAfterScan` and the files are placed by `artifactrevision.PlaceImport`, which the import of the API uses too. A revision that is available, in progress, waiting for an approval or with a request is left as it is and the scan is succeeded. A report with other than one revision to import, a soft deleted artifact, no default storage, or a vfolder that was asked for and is gone (`target_vfolder_requested` is true and `target_vfolder_id` is NULL) fails the scan. A settled scan clears `credential_id`, so the credential purge does not wait for it. An import is limited to one active one per (registry, model), the model id without regard to case (`uq_artifact_registry_scans_active_import`). A second request for the same model is a Conflict with the code `artifact-registry-scan_create_conflict`, which differs from the other Conflict (`artifact-registry_update_conflict`). Another model, another user and a scan of the whole registry do not block each other; a scan of the whole registry is one active scan that is not an import. The apply of a report upserts the artifact and the revision by (registry, name) and (artifact, version) (a missing one is added, an existing one gets its readme and source times changed, and the last writer wins) and an import locks the revision with `FOR UPDATE`, so scans that run together do not delete or break each other's rows. `user_owner` has the five operations of `credential`, so a user makes a credential of its own scope; `manager seed apply` again reaches the existing roles, so no migration is needed.
- A table with a unique key on a kind column (`client_ip_masking_policies.target_type`) answers a second create with Conflict through `db.TranslateError`.
- A write that must not race a change of another row reads that row with `FOR KEY SHARE` (the `virtual_entities` node of a label target) or `FOR UPDATE` (the metric preset row before its target type and labels are checked).
- The audit writer and the stores that write login history read the masking policies in the same transaction and store `client_ip` as the masked value (`clientipmasking.MaskWrite`). A search masks the address again with the policy in the transaction of the read, so a change of the policy applies to the records already stored only when it makes the policy stricter.
- A bulk get whose ids all have no owner answers a Forbidden failure per id and does not call `ReadBulk`, which rejects an empty item list. The store test of each entity with a served order calls `searchtest.CheckOrderIndexes` for the whole order map, with no order left out. The check sees only a Seq Scan; `0057_order_indexes.sql` gives each order field that had no index a `(column, id)` index, and a nullable column that sorts NULL last in both directions also `(column DESC NULLS LAST, id DESC)`.
- `retention_policies.retention_period` is an interval written in whole days by `make_interval(days => ...)`; the store reads it back as days from the months, days and microseconds of the interval.
- A write on a label names its owner, so the store reads the owner of the label from the primary before the gate decides, and the body checks the row again.
- The audit log read declares `ReadStandbyPermissionOnly`, and the scopes of a page are read in one statement after the page.
- The list of the presets under categories is a `pipeline.ReadNested`: the parent gate is the READ of each category and the end gate the READ of each preset, and a page is cut after the presets the acting user may not read are left out.
- `sqlc.yaml` types the foreign key columns of the storage, vfolder and artifact tables by the entity of the table they refer to; `tools/dbschema` checks it.
- The execution environment table (`execution_environments`) and `agents.execution_environment_id` have the type `entity.ExecutionEnvironmentID` by the `sqlc.yaml` overrides. `agents.execution_environment_id` is nullable, so it is a pointer. The device attribute map column of the environment (`gpu_device_attributes`) is jsonb and `[]byte` in sqlc; the store converts them with `DecodeStringMap` and `EncodeStringMap` of `domain/executionenvironment`.
- `networks.owner_session_id` has the type `entity.SessionID` by the `sqlc.yaml` override. It is nullable, so it is a pointer.
- `networks.allowed_scope` is `isolated` or `project` (check constraint, default `isolated`). `execution_environments.network_isolation` is `NOT NULL DEFAULT true`, and `gateway_namespace` is nullable and never empty.
- A migration test seeds the rows in the shape of the schema before the migration, applies only through the migration it checks (`upThrough`, `openThrough`) and reads the result; a row a migration cannot convert stops it with the rows listed (`internal/store/common/migrate`). A test copies a template database that applied the migrations up to its start point (`dbtest.NewFrom`). When the tests of an area start from the same seed, they copy a template that applies the migrations of `before`, runs the seed and applies the migrations through `through` (`dbtest.NewSeeded`; every file of `before` must be in `through` with the same content). `through` is the migration before the area when the test applies the rest itself, and the last migration of the area when the test only reads the result. A test whose subject is the final result of several migrations applies through the last one it needs and names the reason in a comment. A new migration does not change the expected values of the tests of earlier ones. The test of an area ends at its last migration, so the tests that apply every migration to a database with representative rows of the session, storage, policy, user and deployment areas (`TestEveryMigrationAppliesTo...` in `full_apply_test.go`) check that those rows pass every later migration. They do not cover every row shape of an area.
- The migration `0073_app_config_defaults.sql` puts the slot types `cpu` and `mem` (required) and three app config definitions into every database `dbtest.New` makes. A DB test that adds a slot type of those names uses `ON CONFLICT DO NOTHING` or reads the id, and a test that creates sessions with its own slots clears `required` of the two (`sessiontest.New`, `sessionstoretest.New`). `TestAppConfigDefaultsSlotTypesEqualTheSeedFile` keeps the two rows equal to `seeds/manager/resource_slot_type`.
- A table that only links two entities has both ids as its primary key and no `id` column (`image_resource_limits`, `agent_deployment_relations`).
- A migration that converts rows checks the rows it cannot convert first and stops with their count and the names of at most 20; a row the spec says to drop is dropped with a `NOTICE` of the count, and its node, labels, shares and the roles scoped to it go with it.
- A request the worker sends to an outside runtime is stored as a request row with one `status` (`pending`, `succeeded`, `failed`), as `notification_deliveries` and `agent_image_purges` are. The API server inserts the pending row and the worker ends it once (`WHERE status = 'pending'`). A worker with no outside runtime ends the `agent_image_purges` requests as failed.
- The worker keys of the Storage Proxies (`storage_proxy_worker_keys`) are read by the worker store only. The key is stored in the encrypted form of `domain/secret` under a key encryption key that only the worker config holds (`-storage-proxy-key-encryption-file`), and the migration grants the table to no role: the operator grants `SELECT` and `INSERT` to the worker role, so the API server cannot read it. The Storage Proxy of a volume comes from the worker config (`-storage-proxies-file`); with none configured the vfolder Machine keeps the fake `StorageProxy`, and with one or more a volume none serves is an error. The attempt state of the requests (`storage_proxy_attempts`) is one row per operation on its runtime object (a foreign key with `ON DELETE CASCADE`, so the purge of the vfolder deletes it); the worker role needs `SELECT`, `INSERT` and `UPDATE` on it, the first write of an attempt (`StartAttempt`) wins only when the stored attempt is older, so of two writers only one writes the expiry, and an update of the attempt (`SaveAttempt`) never changes the expiry.
- The user directory (`vfolder_user_directories`) is a field of the vfolder: one row per vfolder and user, with its own Machine in the worker. The API server records the row as `creating` in the session create transaction, whatever the state of the vfolder, and sets a `failed` row back to `creating` (`reset`) unless its `failure_code` is `owner_mismatch` or `vfolder_failed`; the reset also clears the observation of the earlier operation in `runtime_objects`. The API server never writes `storage_proxy_attempts`: the Storage Proxy client marks an attempt dead when it reads a final failed state or a rejected request, so the request after a reset is the next attempt.
- `kernels.id` and `kernel_groups.id` of a session are field ids, read as `entity.KernelID` and `entity.KernelGroupID`. A session create fills the values it settles in the order of the request, the session profiles and the resource group defaults.
- The session API checks a policy value such as `max_tier` or `max_containers_per_session` against the lowest value of the policies that apply. The domain scope of a search has no form in the common packages and answers `NotImplemented`. The kernel group relation filters (`kernelGroupEnviron`, `kernelGroupResourceSlots`) are two-step relations through the kernel groups of the session. In a scoped search, the agent `sessions` and `kernels` filters and the session group `sessions` filter see only the sessions the acting user may read, so an unreadable related row is seen as absent. A caller that passes `Gate.Unrestricted` and a global (admin) search are not limited. The integer filters and the label filter are handled. The not operators of a column that may be NULL (`tag`, `batch_timeout_sec`, `network_id`, `session_group_id`, `replica_id`, `user_id`, `requested_starts_at`, `started_at`, `terminated_at`) match its NULL rows too.
- A session create counts the pending sessions of each policy place apart: the own `resourcePolicyId` of the user, the project and the domain counts the owner in every resource group, and the policy of the resource group assignment counts it in that group. Between the count and the insert it holds the advisory locks of the three owners. The READ of the image, vfolders, network, session group and dependent sessions the request names is decided by the pipeline before the write through `References()`, and a rejection is recorded as a rejection. The image and vfolders a session profile fills in are known only after the profiles are resolved, so they are asked with `Gate.Single` inside the write.
- The domain, main kernel group, allocation and dependent sessions of a session response are read by `Details` once for the whole list. The REST `dependencies` is filled by one more `BulkGet` of the readable dependent sessions; `designated_agents` is empty because there is no read of the agent entity. The GraphQL `Session.kernelGroups`, `kernels`, `mainKernelGroup` and `KernelGroup.kernels` gather the parents of a request and read them with `KernelGroupsOf` and `CurrentKernelsOf` in one read.
- The kernel groups and kernels of a session are read at once under the READ of the session, and `SelectKernelGroups` and `SelectKernels` of `domain/session` filter, sort and page them in memory.
- The `domain_id`, `main_kernel_group_id` and `resource_allocation` of a session REST response come from one `Detail` read of the store. `designated_agents` is an empty list: no store reads it.
- Every session order field is served by an index on `sessions` (`TestSearchOrdersAreServedByAnIndex`). The `sessionId` of a kernel list filter applies to the kernels of the parent session.
- A kernel of a session create has `cluster_idx` from 1 in its role and the hostname `<role><cluster_idx>`, as in the `expand_kernel_groups_rule` of main. A mount with no destination is mounted at `/home/work/<vfolder name>`.
- The GPU slot of a session is `cuda.mem` alone. `kernel_groups.cuda_devices` is the number of whole devices each kernel asks for (its `cuda.mem` allocation has `requested` 0, and `ReserveAllocations` settles `reserved` as `cuda_devices` times the `device_memory` of the agent). `agent_resources.device_count`, `device_memory` and `device_shareable` (the devices that several claims can share, NULL is none; on the `cuda.mem` row, from the node report) and the SQL function `agent_free_cuda_devices` give the free devices that `FindAgent` and `session.Placement` filter on, and a memory share is placed only on an agent with a shareable device. `ReserveAllocations` also sets `requested` to the settled quantity, and the limit queries (`UserExceeds`, `ProjectExceeds`, `DomainExceeds`) run after the agent is found and count a whole-device kernel as `cuda_devices` times the device memory of that agent; the pending limit at create does not count whole devices. `scheduling_profiles.cuda_share_unit_memory` is the memory of one `cuda.shares`.
- The kernel list of a session reads the kernels a rerun ended too, and keeps only the current kernels when the query has no condition on `state` (`SelectKernels`).
- `BulkGetKernels` and `BulkGetKernelGroups` read kernels and kernel groups by id. They find the owner session inside the transaction with `rbac.BulkFieldOwners` and `FieldOwners` and gate on the READ of that session. An id of another user's session and an id that does not exist are the same failure. The `Kernel` and `KernelGroup` node loaders and the REST `GetKernel` use them.

## pipeline runs steps before and after the body

![pipeline](docs/pipeline.svg)

| Step | write | read |
|---|---|---|
| caller | Actor, request id, client IP, action id | Actor |
| guard | Rejects an empty or repeated input before the transaction | Same |
| position | Records the write position after the commit, and the permission position when the permission graph changed | None |
| tx | Primary, READ COMMITTED | Pool chosen by the write positions, REPEATABLE READ READ ONLY |
| audit | Sets the change mark, runs the inner steps in a savepoint and records the result as an audit row | None |
| gate | Decides the `rbac.Requirement` | Same |

- The step list is fixed inside pipeline.
- A write that changed the permission graph raises the global permission position, so the next read of another user does not go to a standby that has not seen the change.
- In a read transaction the gate and the body see one snapshot. A write settles contention with a row lock and a conditional update.

```go
func Write[T any](ctx context.Context, env Env, w Writer[T]) (T, error)
func Read[T any](ctx context.Context, env Env, r Reader[T]) (T, error)
func WriteBulk[K comparable, T any](ctx context.Context, env Env, w BulkWriter[K, T]) (query.Partial[K, T], error)
func ReadBulk[K comparable, T any](ctx context.Context, env Env, r BulkReader[K, T]) (query.Partial[K, T], error)
func ReadNested[I ID, T any](ctx context.Context, env Env, r NestedReader[I, T]) (query.Partial[I, T], error)
func ReadScopeEach[I ID, T any](ctx context.Context, env Env, r ScopeEachReader[I, T]) ([]T, error)
func ReadUnder[E any](ctx context.Context, env Env, u Under, r UnderReader[query.Result[E]]) (query.Result[E], error)
func ReadReadable[T any](ctx context.Context, env Env, op rbac.BulkOp, r ReadableReader[T]) (T, error)
func ReadPublic[T any](ctx context.Context, env Env, r PublicReader[T]) (T, error)
func ReadSignedIn[T any](ctx context.Context, env Env, r SignedInReader[T]) (T, error)

type Writer[T any] interface {
	Requirement() rbac.Requirement
	Write(ctx context.Context, tx pgx.Tx, g Granted) (T, error)
}
```

| `rbac.Requirement` | Decides |
|---|---|
| `SingleRequirement` | One id |
| `GlobalRequirement` | Global |
| `ScopeRequirement` | Every scope. A scope passes when `Op` or one of `Also` passes it. One scope that none of them passes rejects all |
| `RelationRequirement` | Both ends of a relation |
| `MembershipRequirement` | The bit for the `user` type in the project. Only `pipeline.Join` and `pipeline.Leave` take it |
| `FieldRequirement` | READ of every owner. One rejected owner falls back to the global READ of the field rows |
| `FieldOwnerRequirement` | The bit on the owner of a field row named by id alone. `FieldOwnerResolver` reads the owners before the gate. A missing row and a rejected owner are the same `InvalidInput` |
| `FieldOwnerCandidatesRequirement` | The bit on any one candidate owner of a field row that has several, or else the global READ of the field rows. `FieldOwnerResolver` reads the candidates before the gate. A caller that passes neither gets `InvalidInput`; one that passes the global READ gets the `NotFound` of a missing row |
| `AnyOfRequirement` | Tries the options in order and passes with the first that passes. When all reject, the rejection of the first. An `AnyOfRequirement` in `References()` does not change the kind and targets of the audit entry; the references are decided after the main requirement, and the flag that says so is reset on any exit |
| `SuperadminRequirement` | The role superadmin. Does not read the permission graph |
| `BulkRequirement` | `Targets` of each item. Only a rejected item fails |
| `ScopeEachRequirement` | Each parent as a scope on its own, for the READ of the child type. A rejected parent has an empty list (`ReadUnder` is this for one parent and rejects a scope that names no parent or several as InvalidInput) and the others are read |
| `NestedRequirement` | Each parent, each end |
| `rbac.BulkOp` of `ReadReadable` | The entities the caller may read in a top-level search with no parent scope. A superadmin and a monitor read every entity (`Gate.Unrestricted`); any other caller reads the ids of `Candidates` that `Gate.Bulk` allows. No readable entity is an empty result, not a refusal. `Candidates` must be a bounded set (the gate decides every one): for a large table list the ids page by page and narrow them with the filter of the search |

- `Referencer.References()` adds requirements decided after the main one (the READ of the image a session refers to, the superadmin gate of a field the input sets). One rejection rejects the call. A read before the login is `pipeline.ReadPublic` (no actor, no gate, the public scope only), and its rows are read through `PublicSearch`, which fixes the public singleton as the scope. Its route is put outside authentication with `middleware.Open("POST /api/...").Except(Authenticate)`, by method and full path with the `/api` prefix; an encoded path is authenticated. A rejected field owner is audited as a refusal, and an any-of write is audited with the shape of the option that passed. Usage is in `store/api/pipeline/AGENTS.md`.
- A read of a catalog open to everyone (a metric preset, the names of the data sources and the like) is `pipeline.ReadSignedIn` or `ReadSignedInBulk`: an actor passes, with no permission graph and no audit entry. A standard operation (get, bulk get, search) goes through `standard.SignedInGet`, `SignedInBulkGet` or `SignedInSearch`. Only a catalog with no owner, no scope and no permission type uses them.
- `rbac.Permission` is the permission bits. A `Requirement` holds the operation (an `Operation` with its bit) and the entities that need the bit.

## An owned deployment is decided as its model deployment

- A `deployment` key with a `model_deployments` row is decided as `model_deployment` with the same id (BEP-1104): the node, the permission type and the share cap are those of the model deployment.
- The rule is in `SelectGrantedBits` (`store/api/rbac/queries.sql`) and in no operation, so every path that decides a deployment or a field of it (single, bulk, field owner, relation) follows it without a change; it costs one primary key lookup in that query and no extra query. The checks that the stores of other entities follow it are in `store/api/rbac/owned_deployment_test.go`, because a store test does not import the store of another entity. The history search answers `InvalidInput` for a rejected target as for a missing one, and the check expects that.
- A model deployment that is not migrated (a deployment with no owner that has a revision with a model column) is migrated by `store/common/modelmigration` in one transaction: it locks the deployment and writes the model deployment, the model revisions, `managed_by`, the graph node (`graph.Writer.Mirror`) and a copy of each pending or accepted entity share. The worker job and the writes of the deployment API (a revision that names a model, an activation, a termination) call the same function. The API passes the gate with the permissions of `deployment` before the migration. `0090_model_deployment_permissions.sql` copies the bits of the roles and presets people made. The original share stays, and revoking it leaves the permission of the copy.
- A list of deployments is decided on the scope, which names no row. It asks the READ of `deployment` and of `model_deployment` (`Also` of `ScopeRequirement` and `ScopeEachRequirement`), one query for each, and shows the rows of the bits each scope holds. A list tells an owned deployment by its `model_deployments` row, as a single read does, and not by `managed_by`.
- Exception: a search or aggregate of the whole table (deployments, revisions, replicas) checks the global READ of `deployment` only and returns owned deployments too. It is an API for a superadmin and a monitor.
- An entity share of a `deployment` that a model deployment owns is rejected.

## Rows of a deployment group

- Deleting a group row removes its components, their dependencies and the deployment tokens the group issued by cascade (`migrations/0089_deployment_groups.sql`). The purge of a project and of a user waits while a group row is left.
- The foreign key of `depends_on_component_id` is checked at the commit. An immediate check can fail in the middle of the cascade of a group delete. The delete of a component another depends on therefore fails at the commit, not at the statement, so a request is rejected with 409 only if the store reads the dependencies before it deletes.
- `store/common/migrate/deployment_groups_test.go` checks the constraints and the cascade.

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
- An entity with no soft delete does not implement `standard.Lifetime`.
- The termination request of an entity with no soft delete is a temporary exception of `deployment` until `standard` has a function for it. A `pipeline.Writer` type in its store writes `desired_state` and calls the history record and the wakeup directly. When `standard` has the function, switch to it.
- An order field on a nullable column maps it with `search.NullableCol`; with `search.Col` a descending order puts the NULL rows first.
- A store test checks the index of each order field with `searchtest.CheckOrderIndexes` and leaves no field out. A new order field comes with its index in a migration.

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
- The immediate purge of an entity with no state is `standard.PurgeNow` and `PartialBulkPurgeNow`. Only an entity whose gate is decided by its own id (`Ops().Purge`) uses it; an entity decided by its owner (entitylabel) does not. The entity implements `Immediate` (`Rows` with `Lock` and `PurgeRow`) and sets `standard.Env.Graph` (when it is nil, an Internal error that carries the operation of `Ops().Purge` or `PartialBulkPurge`). `Lock` is a query that reads with `FOR UPDATE`, so the settings stores add one. The delete statement of `PurgeRow` is wrapped with `db.TranslateError(err, type, errcode.Purge)` so a foreign key violation is a Conflict. The row lock, the delete (`row.Purge`) and the graph teardown run in one transaction and the deleted row is returned. An id that does not exist is NotFound for a request the gate passed, and a user without permission gets Forbidden whether or not the id exists. An update or a purge of an entity with an id whose gate is the global gate (`GlobalRequirement`) cannot use `standard.Update` or `standard.PurgeNow`, because both use the `SingleRequirement` of the id. Such a write implements `pipeline.Writer` itself.
- When the `Searchable` of an entity that has child tables implements `Filler` (`Fill(ctx, tx, items)`) too, `GlobalSearch` calls it once with the items of a page that is not empty. `Fill` reads the child rows once, sets them on the items and changes neither their order nor their count. The `Rows.Read` of Get, BulkGet and ReadNested does not call `Fill`, so it fills the children itself. Assert the implementation in a test with a local `var _ standard.Filler[T] = ...` (the lint rule bans a package-level var).
- When `Rows` also implements `BulkRows` (`ReadMany(ctx, tx, ids, op)`), `standard.BulkGet` reads the ids of a request at once. An id it does not return is read with `Read`, so its error is that of a single read. Other `Rows` are read one `Read` for each id.
- standard writes the transition record when `Change` is `Changed`, and sends the wakeup after the commit for a purge request. `Missing` is NotFound.
- Entity implementations live only in `store/api/<entity>` and `store/worker/<entity>`.
- The global search of an entity that has a child table read with each row (`image_resource_limits`) is a `Searchable` with a `Filler`, run through standard. A search that is not global (scope, public, list under a parent) has no counterpart in standard, so it is a `pipeline` read type that fills the child rows of a page with one more statement.
- An update takes the row lock before it reads the values it derives from (`images.accelerators` from the labels), and a request that a restricting foreign key would keep in `purging` (a purge request on an image a deployment revision preset refers to) is a conflict under the same lock.
- The store test of an entity calls `searchtest.CheckOrderIndexes` with `SpecOf` of `export_test.go`, so each order field has an index.
- A test that puts a namespace in `purging` also sets `desired_state = 'purged'`: `ck_container_registry_namespaces_purge_request` rejects a `purging` row without it.
- A scoped search checks the permission first and then that every namespace of the request exists (not found otherwise), so a rejected request does not tell whether a namespace exists.
- An entity with no soft delete (the container registry server) implements `Rows`, `Edit` and `Searchable` and not `Lifetime`. Its purge request has no `standard` function, so the store does not provide it yet.
- A create of a child row whose parent has a state (a container registry namespace under a server) reads the parent under a share lock in a `row.Precondition`: a missing parent is not found, and one whose purge is requested or under way is a conflict.
- A check that needs a value of another row (the type of the server for a namespace) runs in the `row.Precondition` of the create, and in `Update` of the `row.Updater` for an update, which reads that row in the same transaction.
- `searchtest.CheckOrderIndexes` checks the order fields of an entity store; the order by `url` of the container registry server is served by `container_registries(url, id)`.
- The default search of an entity with a purge request (`state = ready` when the filter names no state) still returns a row whose `desired_state` is `purged` and whose `state` is `ready`. It drops out of the result when the worker sets `purging`.
- A user or a project that is not stateless is deleted and purged by the worker, like a domain. A delete of a personal project and a purge request of a personal project that has an owner are conflicts the update statement rejects. The user store takes a `user.PasswordHasher` in `Deps` (`PBKDF2Hasher`: `pbkdf2_sha256$<rounds>$<salt>$<hash>`, 600000 rounds, 32-byte salt, hex, as the Python manager) and writes `users.password` NULL for a create with no password. A user create also inserts the personal project of the user (`project.PersonalName`, the default policies of a project) in the same transaction.
- A store package uses no function-typed field, function argument or function literal. The only exception is an argument of a function outside this module (`pgx.BeginFunc`, `pgx.CollectRows`).
- The entities of one app config topic share a package (`store/api/appconfig`, `domain/appconfig`): app config definition, allow list item and fragment. One store type serves each entity.
- The filter conversion of the error log uses a function with a type parameter (`valueCond`), not function values, to turn the equality, inequality and membership operators of a column into conditions.
- An empty `AND`, `OR` or `NOT` list of a filter sets no condition: the conversion and the store both skip it. An empty filter on an integer column (`rank: {}`, `requestStatus: {}`) is `InvalidInput`.
- An integer input (`rank`, `requestStatus`) is range checked to 32 bits by the API conversion layer (`appconfigapi.Rank`, `errorlogapi.RequestStatus`) before it reaches a store; a value outside is `InvalidInput`.
- The audit target of a write that creates a field (an error log) is the owner of its requirement. Naming the same owner through `AuditTargets` records it twice.
- A fragment create by name with no definition of that name is `InvalidInput` (400), a wrong reference in the body. The lookup is `:many` so that no row does not become `NotFound`.
- An allow list item create with a definition id that does not exist is `InvalidInput` (400) through the foreign key violation.
- A fragment create for a definition with no allow list item answers `InvalidInput` with a message.
- The merged read of app configs (`ReadMerged`) asks the gate in the user scope of the requester through `pipeline.Read` and reads from the standby. The read that needs no login (`ReadPublic`) implements the `PublicReader` of `pipeline.ReadPublic` itself. A public row has a NULL scope id, so the statement of `PublicSearch` (a scope id equal to the public singleton) does not match it, and the read is a merge query of the public fragments only.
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
- A write of a worker store does not check the lease term, except `ReportFromEnvironment` of `store/worker/agent`, which reads the lease row `FOR SHARE` in its transaction and rejects a write under another term or holder. It is the one read of the `leases` table outside `store/worker/lease`. `agents.execution_environment_id` is `ON DELETE RESTRICT`: an environment that an agent names cannot be purged. `DeleteRemovedEnvironmentLeases` of `store/worker/lease` parses the environment id out of the lease name, so that its `NOT EXISTS` uses the primary key of `execution_environments`; the prefix match on the lease name scans `leases`, which the query marks with `@sqlc-vet-disable`.
- The entry point (the API authentication middleware, the worker) puts the actor in the context, and history reads it from there. A context with no actor is an error.
- The history search of the API server (`store/api/history`) reads `runtime_observations` as well as `transition_history` and merges the two newest first. An observation is a record of the category `observed_state`: `to_state` is its state, `from_state` the state of the previous observation of the same external object, and it has no actor. A condition on the actor or `from_state` excludes the observations. An offset page reads both tables down to the end of the page, so `Options.MaxOffset` bounds the offset. A category condition that selects one table reads that table only. A cursor page orders the items of both tables by `(created_at, id)`, newest first.
- A session template (`store/api/sessiontemplate`) has no desired state, so its purge deletes the row at once (`standard.PurgeNow`) and only a soft deleted template is purged. Its kernel groups, environment, resource slots and mounts are rows of child tables that an update replaces as a whole.
- A table that reaches the worker store through a foreign key of another table is not named by the domain purge query. The `networks` table belongs to a project, so the domain purge reads its projects only.
- A user and a project have an owner: the purge of the domain (and of the owner of a personal project, the user) writes `desired_state` `purged` to a child in `ready` or `deleted`. The Machine moves a `ready` child with the Step `begin_purge` from `ready` (`lifecycle.OwnedTransitions`), which also sets `deleted_at`. The Action `request_children` of the domain and of the user writes that request, with a `desired_state` history row for each child, while the purge waits for the children it names (`WithChildren`). `request_children` wakes the Machine of the requested child type through `wakeup.Notifier` after the commit (the loop of a Machine wakes its own type only).
- A purge deletes the children it owns: the session groups, session templates, vfolder auto mounts and auto generated files of the user or the project, each with its node (`graph.Teardown`), and the app config fragments of a user (the foreign key to `virtual_entities` is not CASCADE), its keypairs and its error logs. The bootstrap scripts go with the row by foreign key. `WithChildren` names the children another entity purges (deployments, sessions, vfolders, model cards, networks, the personal project) and a user or a project whose session group a replica group of another deployment names (`replica_groups.session_group_id` is RESTRICT).
- A user create runs in one transaction: the row, the node, the preset roles, the auto_assign roles of the user, domain and public scopes, the personal project (name `project.PersonalName`, then `-2` to `-999`, then the user id) with the user as owner, the join of every model-store project of the domain and `projectIds` (duplicates once, a personal project left out; order: project not found 404, the gate `project.JoinOperation` on `projectIds` only, other domain 400, `project.CheckJoin` 409; `ProvisionGlobal` of the project node before the join), and the READ share of the resource policy and storage policy of the user and of its personal project. A project create shares the policies of the project the same way. An update that changes a policy moves that share, and one that sets a password deletes the `login_sessions` of the user. A non-superadmin that updates itself gets 403 (`updateMyUser`).
- Follow-up: an update of `domainId` is rejected with 400, and a domain create does not create its model-store project, so a user create in such a domain joins no model-store project.
- `users.resource_policy` and `projects.resource_policy` are the name columns of main. `0054_nullable_legacy_policy_columns.sql` makes them nullable, so the v2 stores do not fill them (`users.sudo_session_enabled`, `projects.total_resource_slots` and `projects.allowed_vfolder_hosts` are filled with constants). The last migration of the policy area drops the two columns.
- The failed logins are in `login_failures` (a credential failure is counted for each `(provider_slug, login_name, client_ip)` and a second factor failure for each `(user_id, client_ip)`; a row holds the failure count and the time the count is forgotten). main keeps the same values in the session store under `login_history_<name>`, with the limit 10 failures and the block 1200 seconds (`loginfailure.Default`). The block lasts from the failure that reaches the limit until `expires_at`, and a failure while blocked does not extend it. The values of the group claim of a login method instance map to projects in `auth_provider_project_relations`, not in a JSON column. The v2 manager has no login path, so nothing calls `loginfailurestore.Store` (`Check`, `RecordFailure`, `Clear`, each by a `loginfailure.Key`) yet.
- A worker store write that must not roll back the rest of a batch when one row fails or is rejected (the write of an artifact revision, the creation of a replica and its session, the report of an artifact registry scan, the reservation and move of a session) runs in a savepoint. The row that failed is rolled back, its failure goes to the parent or to a failure row, and the rest commits.
- The worker store makes the session of a replica of a deployment in the transaction of the deployment store (`workersession.ReplicaSessions`, the implementation of `workerdeployment.Sessions`). The session rules are the same `domain/session` functions as the API server uses: the plan (`CreateInput.Resolve`) and the GPU slot conversion (`cuda.shares` and `cuda.device` into `cuda.mem` and the number of devices), the required slots, the state of the image, the mount destinations and the agents of the resource group. It merges the profiles in the order of the API (the project, the personal values of the owner, the user, the domain, the resource group) and checks that the project is ready and in the domain of the owner and that the project and the domain may use the resource group and that the owner is a member of the project (the user needs no assignment of its own). A session create and the effective limits read the same condition: the group is active and assigned to the project and its domain, and the owner of the session is a member of the project. `Project.usableResourceGroups` (`SearchUsable`) reads the same condition without the membership of the owner and needs the READ of the project of the caller. The default order is `created_at` descending, not `is_default DESC, name` as the session create picks: the default group is read with the `is_default` filter. It reads `shmem` from the `resource_opts` of the revision and rejects any other key. It checks no permission (the deployment was made under the permission of its creator) and checks the resource policies against the pending sessions with `session.CheckPolicies`; the limits of the running sessions are kept by the scheduler. A request a rule rejects is returned as `Rejected` and writes no row. The session is `session_type=inference` and is linked to its replica by `sessions.replica_id`. The permission graph node and the first history rows are written as the create of the API server does, and a session of more than one kernel owns a network of the `network_driver` of its resource group too (with no driver it logs a Warn line and makes none). It makes and resets the user directory rows of the project `.local` vfolders it mounts as the API does. When the session create of the API changes, change `ReplicaSessions` too. A scale takes the locks of the owner, the project and the domain of every group that creates a replica in one sorted call (the same key as the API create). The resource options (`resource_opts`) are checked when a revision or a preset is validated and again on the revision made from a preset, which rejects any key other than `shmem` and any value that is not a size with a 400, so a preset made before the rule is rejected when a revision is created from it. The creation of a replica session is not audited; the requests that create and scale the deployment are.
- A Step of `store/worker/deployment` serves its candidates (`ids` NULL, the backoff of its phase, a limit) and the check in the transaction (the ids of the batch, no backoff) with one query whose state and condition are literals, so the partial indexes of the state serve it.
- `store/worker/revisionports` fills the ports and the health check of the model revisions with no port. In one transaction it locks the deployment and then the revision, writes only when the revision has no port and sets `route_changed_at` of the deployment. Workers that run at the same time write a revision once.
- `common/migrate.Open` opens the database for `Up` and logs the NOTICEs of a migration at info with the text in the field `detail`. The log goes to `slog.Default()`.

## An entity with no state purges at once

The purge of an entity with no `state` (the resource group) follows the `Immediate` row of `internal/store/api/AGENTS.md`. Below are the conflict checks of the resource group.

- A foreign key that blocks the delete (`agents`, `sessions`, `deployments`) answers a conflict through `db.TranslateError`. A column that is set to null by the foreign key (`deployment_revisions.resource_group_id`, `session_templates.resource_group_id`) is a `row.Conflict`, because the database does not reject it.
- `resource_groups.network_driver` (nullable, 1 to 64 characters, `^[a-z0-9][a-z0-9._-]*$`) is the name of the default network driver. The resource group API sets it on create, changes it on update and clears it with null. A session of a resource group with none makes no network of its own. Only the format of the name is checked, and the current Kubernetes runtime does not look at the driver. A session that joins a network with `network_id` does not check that the driver matches, and the driver of a network is fixed at the create. A multi-kernel volatile session that is created with no network because the driver is missing logs one Warn line (the session is not rejected).
- A change of `scheduling_profile_id` or `session_profile_id` needs the superadmin. The update write of the resource group store adds a `SuperadminRequirement` to `References()` (it does not use `standard.Update`). A bulk write has no references, so an item that sets one of the fields runs as an update of its own and the other items run as one bulk write. When the foundation gets item references for a `BulkWriter` (a rejected item is a rejection in the bulk record of that item), `PartialBulkUpdate` returns to one `WriteBulk`.
- The response of a purge is the deleted row alone. The API does not read derived values (`resourceInfo`) for it, because the row is gone and the acting user may not read it.
- `session_templates.resource_group_id` has no index. The purge check of that table is its own query with `/* @sqlc-vet-disable */`, so the other conflicts stay under the seq scan check. Remove the mark when the index exists. A template with `state='deleted'` also blocks the purge.
- An index serves the order fields of the resource group search (`created_at`, `name`). `searchtest.CheckOrderIndexes` checks it.
- The relation search specs of the resource group (domain, project, user, storage volume) have no `OrderMap`, so the default order is the key ascending and `CheckOrderIndexes` is not called for them.
- The purge conflict checks are tested against the database for an agent, a deployment revision and a session template. The deployment revision test inserts the revision row alone with the foreign keys off, because the check reads only the `resource_group_id` column.
- The mark column that limits a default to one (`artifact_storages.is_default`) is guarded by a partial unique index. A create or an update that sets the mark first clears the former mark in the same transaction, and the index rejects the one that sets the mark at the same time in another transaction as a conflict.
- A BulkWriter whose item learns an audit target in its body (a storage that lost the mark another item took) implements `pipeline.BulkAuditTargeter`. Its targets are added to the audit targets of the item, as `AuditTargeter` does for a single write, and `bulk_test.go` tests it.
- The `settings` column of `auth_providers` is `entityext.Settings` through an override in `sqlc.yaml`, as for the notification channels, and `store/common/schema/tables.go` is generated from it.
- `db.TranslateErrorMsg` is `db.TranslateError` that gives a foreign key violation of a write the message of its constraint, so a create or an update says which id names a row that does not exist (the login method instance uses it for a project, a domain and a resource policy). `errors_test.go` tests it without a database, with a `pgconn.PgError` built by hand.
- The login store (`store/api/login`) has no gate: a credential, a challenge or the session cookie proves the request. A challenge is found by the hash of its text and the hash of the login-start cookie together and is deleted when used, so a wrong cookie leaves it. `errcode.TooManyRequests` (429) is the answer to a login key over the failure limit.
- `errcode.Unavailable` (503) is a feature the installation has not set up (a metric query with no metric data source), or an outside service a request cannot be served without for now (the read of the model definition file from the Storage Proxy in the creation of a model deployment, BEP-1104); `errcode.BadGateway` (502) is another outside service that did not answer or failed.
- `db.TranslateErrorMsgs` gives a not-null violation the message of its column (`Messages.NotNull`, keyed by table and column), so a create whose value comes from a default row that does not exist names the missing value.
- `db.TranslateError` gives a CHECK a message by the suffix of its name: `_settings_object` and `_settings_size`, and `_config_object` and `_config_size` of a `config` column (`data_sources.config`).
- `metric_charts.target_id` has no foreign key: a chart stays when its target is purged. A create locks the `users` row `FOR NO KEY UPDATE` before it counts, so concurrent creates do not pass the limit per user. Every write of a chart locks the `users` row before the chart row (`FOR SHARE` except the create), the order of the purge of a user (`users`, then the cascade).
