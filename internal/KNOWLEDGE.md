---
name: v2-entity-rollout-precedents
type: decision-table
description: "Precedents settled in the domain pilot for the v2 entity rollout: polymorphic owner and RBAC ownership, relation operation names and permissions, history layers and actor, DataLoader and GraphQL selected reads, scope of the domain port and field mapping, role preset propagation, entity extension wiring, secret re-encryption, fair share and usage bucket, and the resource group port (resourceInfo and maxPerNode, aggregate groups, relation filters rejected, session template purge check with sqlc-vet-disable)"
scope: internal
keywords: [role preset, role user relation, entity extension, registries, secret re-encryption, fair share, usage bucket, GROUPING SETS, domain pilot, entity rollout, relation, link, unlink, enable, disable, virtual_entities, Gate, monitor, DataLoader, transition_history, EncodePairID, resource group, resourceInfo, maxPerNode, aggregate, relation filter, session template, sqlc-vet-disable]
sources:
  - internal/store/api/permission
  - internal/store/api/rolepreset
  - internal/store/api/role
  - internal/manager/app/registries.go
  - internal/manager/app/secretscmd.go
  - internal/store/api/secretreencrypt
  - internal/store/api/fairshare
  - internal/store/api/usagebucket
  - internal/domain/fairshare
  - migrations/0001_initial_schema.sql
  - migrations/0003_domain_drop_legacy_columns.sql
  - internal/domain/rbac
  - internal/store/api/pipeline
  - internal/store/api/rbac/gate.go
  - internal/store/common/row/write.go
  - internal/store/api/domain/relations.go
  - internal/domain/domain/registry.go
  - internal/api/compat/relay.go
  - internal/api/graphql/resolver/node.go
  - internal/store/api/credential
  - internal/store/worker/credential
  - internal/service/containerregistrynamespace
  - internal/api/graphql/resolver/entities.go
  - internal/store/common/secretcol
  - internal/domain/secret
  - proposals/BEP-1065-encrypted-secret-key-storage.md
  - internal/manager/app/main.go
  - internal/worker/app/main.go
  - internal/store/api/resourcegroup
  - internal/api/rest/resourcegroups
generated:
  by: claude-code/opus-5.5
  at: 2026-12-09
updated:
  by: claude-code/opus-5.5
  at: 2026-12-16
status: stable
---

# Precedents settled in the v2 entity rollout

These are the decisions made in the domain pilot. Follow the decisions in these tables when porting the next entity and do not decide them again. One row is one decision and the place where it is fixed.

## Ownership and permission keep the structure of main

| Decision | Where it is fixed |
|---|---|
| A polymorphic owner is the composite FK `(entity_type, entity_id)` to `virtual_entities` | `migrations/0001_initial_schema.sql` (`fk_*_entity_type_virtual_entities`) |
| The RBAC and ops patterns of main stay as they are in v2 | `internal/domain/rbac`, `internal/store/api/pipeline`, `proposals/BEP-1085/db-api.md` |
| monitor passes like superadmin on a READ operation only. `Gate.Single`, `Gate.Bulk`, `Gate.Unrestricted`, `Gate.Scope`, `Gate.Membership`, `Gate.Relation` and `Gate.Global` use the same decision | `internal/store/api/rbac/gate.go` (`passesAll`), `internal/store/api/rbac/AGENTS.md` |
| A public operation with a requester is a `Scope` decision with the public singleton as the scope. A read before the login has no requester and no decision: it is `pipeline.ReadPublic`, and the rows are read through `PublicSearch`, which fixes the public singleton as the scope | `internal/store/api/rbac/global.go` (`Singletons`), `internal/store/api/rbac/AGENTS.md` |
| A create writes in the order write → permission graph → history. The first state record is made by the `Record` of the spec after it writes the graph | `internal/store/common/row/write.go` (`Recorder`), `internal/store/api/AGENTS.md` |
| A repeated request on an entity that already holds the asked value writes and records nothing. The update returns `Unchanged`, and history records only `Changed` | `internal/store/common/row/write.go` (`Updated`), `internal/store/api/standard/write.go` (`applyMove`) |
| A client IP masking policy applies to one kind of record. The record uses the policy of its kind, else the `default` policy, else keeps the address. `truncate` keeps the network of the prefix, `drop` stores no address, and an address that does not parse is never stored. An IPv4-mapped IPv6 address is masked with the IPv4 prefix and stored as the IPv4 address. An audit log is masked when it is written (as main does). The audit writer and the login history do not call `Resolve` and `Mask` yet (follow-up). Applying the policy of the audit logs, else the default one, when the log is read makes up for it until the audit writer masks. A record v2 writes in between keeps the original address, and a looser policy shows it again | `internal/domain/clientipmasking/policy.go` |
| A retention policy is the period one category keeps its records, with one policy per category. The category does not change after the create; to change it, purge the policy and create it again. The sweep that deletes the records is the worker's and is not in the API server | `internal/domain/retentionpolicy/policy.go` |
| A label is set by its key (`INSERT ... ON CONFLICT (entity_type, entity_id, key) DO UPDATE`), and `updated_at` changes only when the value does. A bulk get of only missing label ids is a Forbidden failure per id. The write reads the `virtual_entities` node of the target with `FOR KEY SHARE`, since the table has no foreign key to it, so it does not race a purge of the target. A label id that does not exist and one the acting user cannot read are both Forbidden. A write to a target in `purging` is not rejected yet (follow-up). The scoped search reads the labels of several targets with `rbac.FieldRequirement`, from the standby that has replayed the write positions of the user and of the permissions: every target is read or none | `internal/store/api/entitylabel/write.go`, `internal/store/api/entitylabel/search.go` |
| An audit log record is read by the same path as the transition history: offset and cursor searches in the order `created_at DESC, id DESC`, the cursor search leaves out the newest `Options.Settle` (5 seconds), and the scopes of a page come from one statement. The scoped read gate is `rbac.FieldRequirement` (the target READ, or the global READ for a purged target). The aggregate needs a `createdAt` condition with `before`, `after` or `equals` | `internal/store/api/auditlog/search.go`, `internal/store/api/auditlog/aggregate.go` |
| A metric preset and a metric preset category are owned by the public scope, so a signed-in user reads them when an `auto_assign` role preset of the public scope gives READ on `metric_preset` and `metric_preset_category` (the public search is a scope READ, a single get a READ of the row). A preset is checked against the template rule on create and update (only `${{labels}}`, `${{window}}` and `${{group_by}}`, no `{% %}` or `{# #}`), an agent preset takes no `backendai_session_id`, `backendai_kernel_id`, `backendai_user_id`, `backendai_project_id` or `backendai_deployment_id` label (an update checks the changed values joined with the row read `FOR UPDATE`), its target type is fixed while an auto scaling rule or an idle checker uses it, and a purge of a preset in use is a conflict (RESTRICT foreign keys). A run of a preset is decided by its target type, see below | `internal/store/api/metricpreset/specs.go`, `internal/domain/metricpreset/metricpreset.go` |
| A scoped or admin run of a preset reads the preset in the public scope, then decides on its target type: a session preset by the READ of the session or deployment, or of `session_metric` in the user, project or domain scope, or globally for an agent or resource group scope; an agent preset by `agent_metric` in an agent or resource group scope; a preset with no target type only by the admin run, which reads the series of nodes only. A preview is decided by the global CREATE of `metric_preset`. The server renders the template, parses the PromQL and adds the scope label to every series selector (`backendai_session_id=""` for the series of a node), so a template that leaves out `${{labels}}` does not read another scope. A range query of more than 11000 steps per series is a 400. The metric store address is the flag `-metric-store-url` (env `BACKEND_AI_METRIC_STORE_URL`); empty answers an internal error. The worker reads the same address with the same flag (the metric of the auto scaling rules of a deployment); with none, a deployment that has a rule gets a "the metric store is not configured" failure row at the backoff interval. A series with no `backendai_deployment_id` label has no value, so it does not scale | `internal/service/metricpreset/service.go`, `internal/domain/metricpreset/run.go`, `internal/store/api/metricpreset/run.go`, `internal/manager/app/main.go`, `internal/worker/app/main.go` |
| A change of the name, the template or `autoAssign` of a role preset (`propagateFields`) and of its permissions (`propagatePermissions`) reaches the roles made from it in the same transaction, in batches of `rolepreset.PropagationBatch` (200) by id order | `internal/store/api/rolepreset/propagate.go` |
| A permission change of a role whose source is system is a 409 | `internal/store/api/permission/write.go`, `internal/domain/role/rules.go` |
| `role_user_relations` is written by the role store with `granted_by` and creates no graph row. A project role is granted only to a member of the project, and unlinking the last role keeps the membership | `internal/store/api/role/users.go` |
| The READ of an entity is decided only by the permission of the roles of the scope that holds the entity, and does not rise to a scope above it. A role of the global scope does not read a role made in a domain, and a role made from a preset is read by a role of that domain scope | `internal/store/api/rbac/queries.sql` (`SelectGrantedBits`) |

## Labels and lists under a parent

| Decision | Where it is fixed |
|---|---|
| A label is a field of the entity it is attached to. Whoever may read the entity may read its labels, and a search by label adds no permission check | `internal/store/api/search/labels.go`, `internal/store/api/entitylabel` |
| A list under several parents whose child type is decided in the scope of each parent is a `ScopeEachRequirement`. A parent that is not allowed has an empty list and does not fail the others, unlike `ScopeRequirement` | `internal/domain/rbac/requirement.go`, `internal/store/api/pipeline/operation.go` (`ReadScopeEach`) |
| The parent id fields (`RolePresetId`, `RoleId`, `VfolderId`) that a list under a parent and the child condition of a relation filter receive are applied together (AND) with the join condition, not dropped | `internal/store/api/rolepreset/search.go`, `internal/store/api/role/search.go`, `internal/store/api/vfolder/search.go` |
| When the decision of the parent scope differs from the decision of a session (a session belongs to a project or a user), a list of sessions under a parent asks the READ of the parent and of each session with `ReadNested` and cuts the page from the sessions the user may read. The total counts those sessions only | `internal/store/api/resourcegroup/sessions.go` |
| A filter on a to-one relation (`channel`, `domain`, `category`, `rolePreset`, `registry`, `definition`) is rejected as invalid input because the search frame has no primitive for a condition on the parent | `internal/api/rest/notificationrules/filter.go`, `internal/api/rest/artifacts/filter.go`, `internal/api/rest/roles/filter.go` |

## Relation operations have fixed names and permissions

| Decision | Where it is fixed |
|---|---|
| The operations are named link, unlink, enable and disable, and bulk takes the `partialBulk` prefix. A business verb such as assign or revoke is not used | `proposals/BEP-1086/scoped-writes.md` |
| The permission is required on both ends. link is CREATE, unlink is SOFT_DELETE, and enable and disable are SOFT_DELETE (the restore and the soft delete of a relation) | `internal/domain/domain/registry.go`, `proposals/BEP-1086/scoped-writes.md` |
| link and unlink of one relation pass `rbac.RelationRequirement`, and partialBulk passes `rbac.BulkRequirement` (`BulkRelations`), to pipeline. `Targets` of a bulk item is both ends | `internal/domain/rbac/requirement.go`, `internal/store/api/pipeline`, `internal/store/api/domain/relations.go` |
| project ↔ user is a membership, not a relation, and behaves as the roster writes of the Python manager. A join shares the project to the user capped to READ in the permission graph and grants the auto_assign roles of the project in state `ready` and the named role; a leave disowns the user and takes back every role of the project. `association_groups_users` is not written. The decision is the bit for the `user` type in the project. `pipeline.Roster` (`roster.go`) offers the same role writes to a user that joins a scope on create (`Enroll`), grants only the auto_assign roles of an owning scope (`GrantScopeRoles`) and serves a change of the domain of a user (`MoveUser`). | `internal/store/api/pipeline/membership.go`, `internal/store/api/pipeline/roster.go`, `internal/store/common/graph/membership.go` |
| A value change of a relation is `update<Relation>` and requires UPDATE on both ends. Only the rule exists and there is no implementation | `proposals/BEP-1086/scoped-writes.md` |
| link of an already joined pair is a conflict (409) for a single request and for partialBulk | `internal/store/api/domain/relations.go` |
| The operations of a relation run in a store of that relation. The entity store returns the relation store (`Store.Registries`), and the API takes the interfaces of the entity and of the relation apart (`domainapi.Stores`) | `internal/store/api/domain/relations.go`, `internal/api/domainapi/domainapi.go` |
| The Node id of a relation is a composite key of both end ids (`compat.EncodePairID`). `node` returns it only when READ on both ends exists and the pair is joined, otherwise null | `internal/api/compat/relay.go`, `internal/api/graphql/resolver/node.go` |
| The partial bulk create of the user and the project store runs the single `Create` for each item in its own transaction, and an item that fails is in `Failed` with its index. `unblockUserLogin` is `UnblockLogin` of the user store (the global UPDATE of the user type): it deletes the `login_failures` rows of the email and the username of the user. The searches reject a filter on a relation of the entity rather than ignore it | `internal/store/api/user/ops.go`, `internal/store/api/user/unblock.go`, `internal/store/api/project/ops.go` |
| A write whose target is a name and not an entity id (enable and disable of an entity extension) adds the name to the description of its audit entries through `pipeline.AuditDetailer` | `internal/store/api/pipeline/env.go`, `internal/store/api/entityext/store.go` |
| An entity that uses entity extensions adds a registry field to `registries` in `manager/app`, registers its built-in entity extensions in `newRegistries` and lists the registry in `switchables`. A slot finds its registry in `storeDeps.registries` by type assertion. When one entity owns two registries (`scheduler` and `agent_selector` of the scheduling profile), `Kind()` tells them apart. An entity with built-in entity extensions only keeps its registry in the slot (`artifactStorageSlot.registry`) and hands it to another slot with `slotOf`, and it is always enabled until the registry joins `registries` | `internal/manager/app/registries.go`, `internal/manager/app/schedulingprofile.go`, `internal/manager/app/artifactstorage.go` |
| The gate of a field row named by id alone is the bit on its owner. `FieldOwnerRequirement` fixes the requirement before the DB read, and `FieldOwnerResolver` reads the owners before the gate. A missing row and a rejected owner are the same `InvalidInput` | `internal/domain/rbac/requirement.go`, `internal/store/api/pipeline/gate.go` (`decideFieldOwner`), `internal/store/api/pipeline/AGENTS.md` |
| A field row with several candidate owners (the scope search of an audit log record) passes `FieldOwnerCandidatesRequirement` on the bit of any one candidate or on the global READ. `FieldOwnerResolver` reads the candidates before the gate. A row with no candidate passes through the global READ only | `internal/domain/rbac/requirement.go`, `internal/store/api/pipeline/gate.go` (`decideFieldOwnerCandidates`), `internal/store/api/auditlog/scopes.go` |
| One of several requirements passes with `AnyOfRequirement`; the READ of a referenced entity and the per-field superadmin gate of an input are declared with `Referencer.References()`. A route that is read before the login is listed in the `openPaths()` of its slot (`"<METHOD> /api/..."`) and `newHandler` serves it without authentication. Only a route with a method and no path variable can be open. The entity store does not call `Gate` itself | `internal/store/api/pipeline/env.go`, `internal/store/api/pipeline/AGENTS.md` |
| A read before the login is `pipeline.ReadPublic` (the public scope only, no actor, gate or audit), and its route is put outside authentication with `middleware.Open(...).Except(Authenticate)` | `internal/store/api/pipeline/operation.go`, `internal/api/middleware/middleware.go` |
| The default registry is the `is_default` of the relation between a project and a container registry namespace (`project_container_registry_relations`). A change is `update<Relation>`, implemented when the project moves to v2 | `migrations` (`uq_project_default_registry`) |
| The relation between a domain and a container registry namespace has only the two id columns (`domain_id`, `namespace_id`). It has no enable, disable or update | `migrations` (`domain_container_registry_relations`) |
| The primary key of an entity table is the UUID `id` and the name column is NOT NULL UNIQUE. A foreign key on the name refers to that constraint until the work of each area changes it to an id foreign key. The three policy tables (`user_resource_policies`, `project_resource_policies`, `keypair_resource_policies`) keep the name as their primary key, and `resource_policies` (UUID `id`) replaces the three. A user, a project and a domain refer to it by `resource_policy_id`, and the old tables stay until the last migration of the series drops them | `migrations/0013_uuid_primary_keys.sql`, `migrations/AGENTS.md` |
| The tables several areas refer to have their v2 names: `projects`, `resource_groups`, `deployments`, `replicas`, `metric_presets`. The column names of other tables change when their entity moves | `migrations/0013_uuid_primary_keys.sql` |
| The id of an entity table and a foreign key column that refers to it have the Go type `entity.<Name>ID` in the generated schema constants and sqlc code | `sqlc.yaml` |

## history has three layers and the actor is an interface

| Decision | Where it is fixed |
|---|---|
| The `category` of history has three layers: `desired_state`, `state` and `observed_state`. health is an observed value | `proposals/BEP-1095-v2-transition-history.md` |
| The completion of a purge is recorded as `purging` → `purged` of `state` | `proposals/BEP-1095-v2-transition-history.md` |
| The actor is a GraphQL interface (user, worker) and REST uses oneOf | `proposals/BEP-1095-v2-transition-history.md` |
| The actor of the request context holds the user who sent the request and the user it runs as, each an id, a system role and a domain. The gate decides for the user it runs as, and the audit record puts the requester in `triggered_by` and the user it runs as in `acted_as` | `internal/domain/requestctx/actor.go`, `internal/store/api/rbac/gate.go`, `internal/store/api/audit/store.go` |

## DataLoader and GraphQL selected reads

| Decision | Where it is fixed |
|---|---|
| Each Node type has one id loader. A single-reference field reuses the loader of the target type, and a list field under a parent uses a loader keyed by the parent id and the arguments. A top-level search has no loader. `node` and `nodes` use a per-request loader, and `nodes` takes 1 to 100 ids. The loaders of the entities after the domain are added by `addNodeLoaders` in the file of the entity (`<entity>.go`). The kernel group and kernel fields of a session use a per-request loader keyed by the parent session id alone (`requestLoaders.sessions`), and the arguments apply in memory to the list that was read | `proposals/BEP-1086/operations.md`, `internal/api/graphql/resolver/node.go`, `internal/api/graphql/resolver/entities.go` |
| The `latestRevision` of an auto generated file and a bootstrap script is read by `requestLoaders.latest`: one BulkGet of the parents and one `BulkGetRevisions` for all the parents of the request. A parent or a revision the caller may not read is the error of its key, so the other parents answer. The node loader of the revision type resolves `node(id)` of a revision and answers null for one it cannot read | `internal/api/graphql/resolver/latestrevision.go` |
| `Kernel.agent` is read by `requestLoaders.kernelAgents`: the kernels of a request are read with one `BulkGetKernels`, and the agent of a kernel the caller may not read is null | `internal/api/graphql/resolver/kernelsearch.go` |
| `totalCount` is counted only when selected, and rows are read only when a row field is selected. When only `pageInfo` is selected, only the order columns of limit+1 rows are read | `proposals/BEP-1086/operations.md` |

## Scope and field mapping decided in the domain port

| Decision | Where it is fixed |
|---|---|
| domain does not provide cursor search and uses offset search only, because it has few rows | `proposals/BEP-1086/operations.md` |
| A lookup operation that reads one row by name is not provided. A read uses search, and the UI changes to read by id | `proposals/BEP-1086/operations.md` |
| domain is not owned by a scope, so it has no scoped bulk write | `proposals/BEP-1086/scoped-writes.md` |
| `allowed_docker_registries` of main moves to the relation table between a domain and a registry | `migrations/0001_initial_schema.sql` |
| `dotfiles` of main moves to `auto_generated_files` | `migrations/0001_initial_schema.sql` |
| `is_active` and `status` of main move to `state` and `deleted_at` | `proposals/BEP-1086-v2-api.md` |
| The aggregate of the container registry namespace rejects a group or an order by `is_global` as invalid input: `search` has no boolean group | `internal/api/rest/containerregistrynamespaces/filter.go`, `internal/api/graphql/resolver/container_registry_namespace.go` |
| The type of a container registry server decides its settings keys and its namespaces: gitlab requires `api_endpoint`, ecr allows `region`, and no other type has a key. local has only the empty namespace, every other type needs a non-empty one, and github requires the namespace setting `owner_kind` (users or orgs). The check is in `domain/containerregistry` and runs in create and update of the server and the namespace; `entityext.Registry`, `containerRegistryTypes` and `credentialTypes` are not built | `internal/domain/containerregistry/kinds.go`, `proposals/BEP-1096` |
| The ecr credential of the seed is `aws_key` only, and the local namespace of the seed is the empty string, as the spec says. Migration 0029 also makes a basic credential for an ecr row that has a password, and carries the `project` of a local row over | `seeds/templates/credential/aws-ecr.yaml`, `migrations/0029_container_registry_split.sql` |
| `total_resource_slots` and `allowed_vfolder_hosts` move to the resource policy later. They stay in the DB and are not exposed in the API | `migrations/0001_initial_schema.sql` (`domains`) |
| The comment of the `0003` migration is wrong about why `allowed_docker_registries` and `dotfiles` were dropped. The migration is not edited and this row is the record | `migrations/0003_domain_drop_legacy_columns.sql` |

## Secret encryption config

| Decision | Where it is fixed |
|---|---|
| The manager and the worker take the `secret-encryption` config (`write-provider-type`, `config-provider`) in one format, from one JSON file (`-secret-encryption-file`). It differs from the unified TOML config of BEP-1065, so the same key list is kept in the TOML and in the JSON | `internal/store/common/secretcol/config.go`, `proposals/BEP-1065-encrypted-secret-key-storage.md` |
| While the Python server and the Go server read the same DB, the key ids, the key values and the write provider of the two configs are kept equal. A value written under a key id that the other side lacks cannot be decrypted there | `internal/domain/secret/provider.go` |
| At start the write provider and the key ids are logged at info and the key values are not | `internal/manager/app/main.go`, `internal/worker/app/main.go` |
| At start the worker copies the last 180 days of the five old scheduling history tables into `transition_history`, newest first, in batches of 10,000 rows. A batch and its position (`transition_history_imports`) commit together, so a restart goes on after the last batch and a row is not copied twice. `-history-import-off` and `-history-import-period` turn it off or shorten it. A failure is logged and does not stop the worker | `internal/worker/historyimport`, `internal/store/worker/historyimport` |
| The admin command (`manager secrets`) runs the secret re-encryption pass (`Runner` of `store/api/secretreencrypt`) with no gate and no audit entry | `internal/manager/app/secretscmd.go` |
| A to-one reference field (`definition` of an allow list item) is read through the node loader of the target and is null when the target cannot be read | `internal/api/graphql/resolver/app-config-allow-list-item.resolvers.go` |
| An error log is a field of a user: the create asks the update of the requester, and the search asks the read of the owner user or the global read. A get, update or bulk update by id reads the owner user in the transaction and asks the gate with `FieldOwnerRequirement` or `BulkFieldOwners`. A log with no owner names itself as its owner, so only a superadmin (read, write) and a monitor (read) pass | `internal/store/api/errorlog/store.go` |
| The settings of a fragment are a JSON object, and an update computes `(settings || set) - unset` in one statement so a key changed at the same time is kept | `internal/store/api/appconfig/queries.sql` |
| A negation (`notEquals`, `notIn`) on a nullable column includes the rows with NULL | `internal/store/api/appconfig/search.go` |
| An integer input (`rank` of an allow list item, `requestStatus` of an error log) is range checked to 32 bits by the API conversion layer and a value outside is 400. The scope type of a REST response is the declared lower case enum value; GraphQL uses the upper case enum | `internal/api/appconfigapi/appconfigapi.go` |

## Resource group moved with gaps

| Decision | Source |
|---|---|
| `resourceInfo` is read per request from `agent_resources` of the alive agents: capacity, used, free and `maxPerNode` all count only the alive agents that are schedulable (as `get_resource_group_usage` of main does): free is capacity minus used and `maxPerNode` the largest capacity minus used of one agent. Reserved slots are not subtracted. An id that names no resource group is NotFound in `Failed` (the first item checks the requested ids with one query), because the gate passes a superadmin and a monitor | `internal/store/api/resourcegroup/info.go` |
| A write answers with empty `resourceInfo` only for a resource group whose resources the acting user may not read (Forbidden), because the read needs READ and the write is already committed. Any other error and an error of the whole call are returned, and a bulk write keeps the values of the groups that can be read. GraphQL adds the Forbidden error to `errors` | `internal/api/rest/resourcegroups/handler.go`, `internal/api/graphql/resolver/resource_group.go` |
| An index serves the order fields of the resource group search (`created_at`, `name`), and `searchtest.CheckOrderIndexes` checks it | `internal/store/api/resourcegroup/store_test.go` |
| The deployment revision test of the purge conflict inserts the revision row alone, without the rows it refers to | `internal/store/api/resourcegroup/store_test.go` |
| The aggregate groups by `scheduling_profile_id`, `is_active` and `is_public` (the booleans through `search.BoolGroup`) | `internal/store/api/resourcegroup/search.go` |
| The session template reference check of a purge is a separate query with the `sqlc-vet-disable` mark, because `session_templates.resource_group_id` has no index. A template with `state='deleted'` also blocks the purge | `internal/store/api/resourcegroup/queries.sql` |
| A search or aggregate filter on `domains`, `projects`, `users`, `sessions` or `deployments` is rejected as invalid input, not dropped | `internal/api/resourcegroupapi/resourcegroupapi.go` |
| The relations of a resource group with a domain, a project and a user are the generic `RelationStore[K]` (`Store.Domains`, `Projects`, `Users`), written with `row.CreateRelation` and `row.PurgeRelation` so the scope governs the resource group. The scoped search (`Store.ScopedSearch`) uses `search.Spec.ScopeLinks` over the three relation tables: the relation, not an assignment, makes a group visible | `internal/store/api/resourcegroup/relations.go`, `internal/store/api/resourcegroup/scoped_search.go` |
| The relation of a resource group and a storage volume writes no permission graph edge, because the storage volume has no graph rows yet. One default volume per group is enforced by a partial unique index (a second is Conflict), so the insert conflicts only on the primary key | `internal/store/api/resourcegroup/storagevolumes.go` |
| The fixtures of the relation tests insert the domain, project and user rows and create their nodes with `graph.New().ProvisionGlobal`. Without a node a link is rejected with `no node for`, and a role of the scope of a domain or a user violates the foreign key to `virtual_entities` | `internal/store/api/resourcegroup/relations_test.go` |
| `Replace…ResourceGroupAssignments` is a `GlobalRequirement` UPDATE on the `resource_policy` type: a role with that bit on the global singleton passes, and an item that names a session profile also needs the superadmin. The replace locks the row of the scope with `FOR NO KEY UPDATE` (the link reads it with `FOR SHARE`), so concurrent replaces of a scope run one after another, and it deletes and inserts the assignments of the scope in one transaction | `internal/store/api/resourcegroup/assignments.go` |
| The three Replace routes of the `resourcepolicies` REST handler call `Deps.Assignments` (the AssignmentStore of the resource group store) and answer 501 when it is missing. The resource policy slot gets that store with `slotOf[*resourceGroupSlot]` and mounts the tag once | `internal/api/rest/resourcepolicies/handler.go` |
| `ResourceGroup.domains`, `projects`, `users` and `storageVolumes` are read through `listLoader`s of the request (one `List` for the resource groups of a batch), and the `resourceGroup` field of the assignment types through the node loader of the resource group. `Project.resourceGroups` and `User.resourceGroups` are a scoped search with filter, order and page, and are not batched | `internal/api/graphql/resolver/resource_group_lists.go` |
| An update that sets `scheduling_profile_id` or `session_profile_id` needs the superadmin besides UPDATE. A refusal is audited as a refusal. A bulk update runs only the items that set those fields as updates of their own, and an error of an item that is not an entity error is the error of the call | `internal/store/api/resourcegroup/ops.go` |
| The store, the REST mount and the resolver wiring of the resource group sit in its registered slot (`resourceGroupSlot`) and its resolver part (`resourceGroupResolvers`). The REST filters use `restfilter`; the list operators of a string filter (`in`, `notIn`, `iIn`, `iNotIn`) are converted too | `internal/api/rest/resourcegroups/handler.go` |
| Until the `config` file (BEP-1088) exists, the default driver of a network comes from `-network-driver` (env `BACKEND_AI_NETWORK_DRIVER`), and only the create is a 400 when it is empty | `internal/manager/app/main.go`, `internal/store/api/network/ops.go` |

## Decided in the image port

| Decision | Where it is fixed |
|---|---|
| An image has a child table (`image_resource_limits`). The global search is `standard.GlobalSearch` with a `standard.Filler` that reads the limits of the page with one more statement. The scoped, public and under-namespace searches are `pipeline` read types that read the limits the same way | `internal/store/api/image/search.go`, `internal/store/api/image/rows.go`, `internal/store/api/image/store.go` (`fillLimits`) |
| The images under a namespace are `ReadScopeEach` with the namespace as the parent scope, and the aliases under an image are `ReadNested` on the READ of the image. A GraphQL field under a parent reads them through a loader keyed by the parent and the arguments (`listLoader`). The loaders of `Image.aliases` and `ContainerRegistryNamespace.images` are `imageAliases` and `namespaceImages` of `requestLoaders`. Those of `ArtifactStorage.namespaces` and `StorageBackend.storageVolumes` are `storageNamespaces` and `storageVolumes` | `internal/store/api/image/search.go`, `internal/api/graphql/resolver/image.go` |
| The Relay id of `ImageAlias` is the pair of the image uuid and the alias uuid (`EncodePairID`), and the `ImageAlias` loader reads the pairs with one alias list | `internal/api/graphql/resolver/image.go` |
| An update changes `type`, `label_overrides` and the resource limits. The scan-decided values (address, digest, `is_local`, `labels`) have no input. `accelerators` is recomputed on each update from the scanned label `ai.backend.accelerators` and the override of the same key, the override first, and a `null` override leaves none | `internal/domain/image/labels.go`, `internal/store/api/image/specs.go` |
| The label `ai.backend.service-ports` of `labelOverrides` is checked for its format, protocols, the range 1025 to 65534, the reserved ports 2000 to 2003, 2200 and 7681, and a port that two services share. `pty` is skipped | `internal/domain/image/labels.go` |
| An image whose purge is requested or under way takes no update and no alias add, and a restore needs a ready namespace. A purge request on an image a deployment revision preset refers to is a conflict too, since the restricting foreign key would keep it in purging. All of them are conflicts | `internal/domain/image/rules.go`, `internal/store/api/image/rows.go` |
| An alias add and remove are writes on the image entity type as a whole (UPDATE, superadmin), and the audit entry names the image | `internal/store/api/image/alias.go` |
| The worker purge deletes the row with its aliases, limits and graph node. It does not delete the tag in the registry (UntagImage is a follow-up), and the purge of the namespace (`owner_purge`) is not handled in this Machine | `internal/store/worker/image/image.go`, `internal/worker/machines/image` |
| `ScanImage`, `SearchImageInstalledAgents`, `PurgeAgentImages`, `Image.namespace`, `Image.installedAgents`, `Image.sessions` and `Image.entityLabels` wait for the scan, the agent, the session and the label stories and keep the not implemented answer | `internal/api/rest/images/handler.go`, `internal/api/graphql/resolver/image.resolvers.go` |
| The notification channel and rule are admin-only global entities. A read response has no `secret`, only the list of its field names (`secretFields`). A rule moves `delivered_until` to now() when it is created and when it is turned on again, so the worker reads only the changes after that. A filter on the `channel` relation of a rule is invalid input because the search cannot express a condition on the parent. The test sends (`testNotificationChannel`, `testNotificationRule`) are sent by the service after the transaction ends, once the store has decided the UPDATE permission and the audit entry, and record no delivery. A channel that does not accept the message is a 400, because a server outside rejecting the message is a fault of the settings of the channel, not of this server. A remote SMTP server with no TLS gets a CRAM-MD5 login only, so the password is never sent in the clear (main also logs in in the clear there). The test also sends to a channel whose type is off. The webhook test of the API server gives the status code and never the response body. The `status` of `artifact.download.completed` is the lower-case v2 state and its `artifact_type` is lower-case, not the upper-case values of main | `internal/store/api/notificationrule/queries.sql`, `internal/api/rest/notificationrules/filter.go`, `internal/manager/app/registries.go`, `internal/service/notification/service.go` |


## Fair share and usage bucket

| Decision | Where it is fixed |
|---|---|
| The scoped search of a fair share lists every target (domains in `ready`, projects that are not deleted, user and project member pairs) joined with the stored rows of the resource group. The search frame cannot join from the target table, so filter, order and page run in Go (`fairshare.Select*`). The cross join reads every target before the page is cut, so the cost grows with the targets. The member pairs come from `entity_memberships`, `virtual_entities` and `scope_bindings` | `internal/domain/fairshare/select.go` |
| A usage bucket field row has no FK to its resource group. Rows of a purged resource group are readable only through the global READ, and the gate of the bulk and node reads is the owner resource group | `internal/store/api/usagebucket` |
| The aggregate of the search frame measures a column of the Spec table only. The usage bucket aggregate, which measures a child table (the usage in the slot table), builds its own `GROUPING SETS` statement | `internal/store/api/usagebucket/aggregate.go`, `internal/store/api/search/aggregate.go` |

## User and project search

| Decision | Where it is fixed |
|---|---|
| The scoped search of user and project does not use `search.Searcher.Scoped`. A scope (domain, project, role, user, resource group, namespace) is a node of the permission graph, not one link table, so the READ of the scope is checked and the scope becomes a condition (`In`, `Exists`) passed to `Searcher.Global`. The users of a project and the projects of a user take their ids first from `entity_memberships` | `internal/store/api/user/scoped.go`, `internal/store/api/project/scoped.go` |
| The resource group assignments are read by the user and project stores with `pipeline.ReadNested`, and the REST response and the GraphQL field use the same read. The storage group assignments are read from the storagegroup store. A REST read or search answers an error when the assignment read of a parent fails, and a write response (create, update, delete, restore, purge, bulk, `UpdateMy`) leaves the assignments of that parent empty and returns the result of the write | `internal/store/api/user/assignments.go`, `internal/store/api/project/assignments.go` |

## Credential and purge of the container registry

| Decision | Where it is fixed |
|---|---|
| A credential has no owner column and its ownership is only the own edge in the permission graph. The scoped search takes the ids from the own edge of the scope, then filters with `id IN` | `internal/store/api/credential/search.go`, `internal/store/api/credential/queries.sql` |
| The secret is stored encrypted in `credentials.secret` as one JSON value. A read decrypts it to compute only the names of the fields that have a value (`secretFields`) and never returns a value. Each row read costs one decrypt | `internal/store/api/credential/store.go`, `internal/domain/credential/kinds.go` |
| The link of a credential and a server is a relation with the credential as the scope and the server as the target. A credential serves one server, and only a kind the type of the server accepts links. A repeated link of the same pair answers already linked, a link to another server answers serves another server, and an unlink of a pair that is not linked answers not linked | `internal/store/api/credential/link.go`, `internal/domain/containerregistry/types.go` |
| `Credential.registry` reads the node loader of the server by the `RegistryID` the credential node got when it was read. It makes no read of its own, so the secret is not decrypted a second time. A credential that serves no server is null | `internal/api/graphql/resolver/credential.go`, `internal/api/graphql/resolver/credential.resolvers.go` |
| The purge request of a server, a namespace and a credential writes only `desired_state`, and the worker Machine (`lifecycle.ReadyPurgeTransitions`) deletes the row. The `request_children` Action asks the purge of the children (the namespaces of a server, the images of a namespace), and the purge waits while a child remains. A credential waits while `artifact_registries` or `artifact_storages` names it. No call reaches an external registry. With these three Machines every table with `state` and `desired_state` has a built slot | `internal/store/worker/containerregistry`, `internal/store/worker/containerregistrynamespace`, `internal/store/worker/credential` |
| The scoped search of the namespaces reads the relation of each kind of scope: a domain scope reads `domain_container_registry_relations` and a project scope `project_container_registry_relations`. A domain scope does not include the project relation. The role of a domain also passes the project scopes the domain owns, so a request for a project scope reads the relation of that project. An empty scope is a 400 at the entrance of the store | `internal/store/api/containerregistrynamespace/store.go`, `internal/store/api/containerregistrynamespace/search.go` |
| A relation filter (`namespaces` of a server, `images` and `projects` of a namespace, `namespaces` of a credential, every `labels`) is decided by `some`, `every`, `none` and `exists`. `every` holds when there is no child. A child filter with no state condition counts the ready children only. A credential has no namespace column, so the search reads the ids of the namespaces of the `namespaces` condition first and filters with an `Exists` on the link table. That read is one statement narrowed to the namespaces the link table holds, once per matching mode (some, every, none). A condition that names more than 1000 namespaces is a 400, and `every` counts the namespaces that do not match. The `images` condition of a namespace does not count the custom images of other users unless the user is a superadmin or a monitor, as the image search does | `internal/store/api/containerregistry/relations.go`, `internal/store/api/containerregistrynamespace/relations.go`, `internal/store/api/credential/relations.go` |
| The `settings` filter of a server is an equality condition on the query keys a type declares (`api_endpoint` of gitlab, `region` of ecr), and a condition on `type` limits the keys to that type. `ContainerRegistryType.queryKeys` comes from the same declaration | `internal/domain/containerregistry/types.go`, `internal/store/api/containerregistry/search.go` |
| A DB test that puts a UUIDv7 in a name takes its last 8 characters: the first 8 are the time, so two rows of the same time get the same name. A test that counts audit entries empties the ones the fixture wrote with `auditLog.reset` first. A rejected attempt writes an audit entry too | `internal/store/api/credential/store_test.go`, `internal/store/api/containerregistrynamespace/store_test.go` |
| The service calls the registry for the namespace quota after the decision of the store (`QuotaTarget`, `ChangeQuota`). The audit entry of a change commits before the registry call and its description names the set or the delete and that the registry call follows. The store makes no external call | `internal/service/containerregistrynamespace/service.go`, `internal/store/api/containerregistrynamespace/quota.go` |
