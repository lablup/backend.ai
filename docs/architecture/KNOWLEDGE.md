---
name: v2-architecture
type: reference
description: The groups of the v2 entities and what they may depend on, fields and dangling fields, the start of a session, and the documents and checks for a change
scope: docs/architecture
keywords: [architecture, entity group, field, dangling field, relation, catalog, recipe, ingress, egress, session flow]
sources:
  - docs/architecture/overview.yaml
  - docs/architecture/organization.yaml
  - docs/architecture/record.yaml
  - docs/architecture/session.yaml
  - docs/architecture/code
  - proposals/BEP-1107-v2-code-layers.md
  - tools/figure
  - proposals/BEP-1097-v2-metrics.md
  - proposals/BEP-1099-v2-kubernetes-runtime.md
  - proposals/BEP-1102-v2-permission-model.md
  - proposals/BEP-1103-v2-logs.md
generated:
  by: claude-code/opus-5.6
  at: 2026-12-27
updated:
  by: claude-code/sonnet-5.6
  at: 2026-12-30
status: draft
---

# v2 architecture guide

Figures show how the entities of v2 are grouped and joined and in which order a request is handled. The guide also names what to look at when you change or review the structure.

## Each document answers a different question

| Question | Where | Changes when |
|---|---|---|
| What is the whole structure now | This guide | The PR of the code that changes the structure |
| How will the structure change and why | A BEP ([list](../../proposals/README.md)) | The design is agreed, before the implementation |
| Which rules does the code of this directory follow | The `AGENTS.md` of the directory and of its parents | The PR that changes the rule |
| Which details were decided before | The `KNOWLEDGE.md` of the package ([internal](../../internal/KNOWLEDGE.md), [store](../../internal/store/KNOWLEDGE.md)) | The PR that makes the decision |

When they differ:

- When the guide and the code differ, find in the BEPs whether the change of the code was agreed. When it was, update the guide; otherwise fix the code.
- When the code has to differ from a BEP, change the BEP first.
- When two BEPs differ, follow the later one that says it changes the earlier one. For example, [BEP-1099](../../proposals/BEP-1099-v2-kubernetes-runtime.md) removes the cluster gateway of BEP-1089.

## Every entity belongs to one group

![The groups of the entities](overview.svg)

| Group | Question | May depend on |
|---|---|---|
| Workloads (`work`) | Does it belong to a project and take up resources | Organization, catalog, resources |
| Catalog (`catalog`) | Does it fill in the values that creating a workload needs | Organization, resources |
| Organization (`organization`) | Does it decide who may use how much | None |
| Resources (`resource`) | Does an administrator register it and share it among the workloads | Credentials |
| Credentials (`credential`) | Does the service use it to connect to a system outside | None |

- A user starts a workload from a recipe of the catalog or directly. The dashed arrows show where a user starts.
- A solid arrow is the direction of a dependency. It goes down or to the panel right beside it. What stands higher depends on more entities; a change of what stands lower affects more.
- The catalog and the workloads both depend on the organization and the resources, so one frame holds them and the lines are drawn once.
- The organization and the resources do not depend on each other. The access and the share that join them are a link (`link`), and no entity depends on a link.
- Credentials are not shared among the workloads, so they are not resources. The login data and the SSH keys of a user identify the user, so they stay in the organization.
- Records and settings (`record`) are outside the groups. They may refer to every group. No entity depends on a record, except the two references to a metric preset below.
- Inside a group, what groups others depends on them: a resource group on its agents, a storage group on its volumes.

Decide the group of a new entity with the questions above. When two questions fit, check first whether it can be split into two entities. When a reference that breaks the rule is needed, agree on it in a BEP and add it with the reason to `exceptions` in `overview.yaml`. The exceptions now:

| Reference | Reason |
|---|---|
| Project, user, resource group → session profile. Project, user → storage profile | The defaults given to them. A link by nature, stored as a column |
| Model card → vfolder | To be settled when it joins the recipe |
| VFolder auto mount, mount of a session profile, mount of a session template → vfolder | It names the vfolder to mount |
| Input item of a recipe → vfolder | Names the default folder of an input |
| Idle checker, auto scaling rule of a deployment → metric preset | The query that the decision reads |
| Credential → container registry | The credential reads the relation, which is in its own table (`container_registry_credentials`) |

### States

| Mark | Meaning |
|---|---|
| Exists | It can be used through the API |
| Partial | It is in the API, and the part the box names is missing |
| Planned | It is not in the API. A BEP decides its name and form |

## Entities differ by where the real thing is

| Kind | Mark in the figures | Examples | When the entity is purged |
|---|---|---|---|
| Only in Backend.AI | None | Project, policy, resource group, storage group | Only the row is deleted |
| Backend.AI makes the real thing outside | "Makes outside" | Session, vfolder, network | The real thing is deleted too. The directory of a vfolder registered with an existing path (`unmanaged_path`) stays |
| It exists outside and is only registered | The "External" area | Cluster, agent, storage volume, image, container registry | Only the registration is deleted; the real thing stays |

## Data is an entity, a field, a dangling field or a relation

| Kind | Question | Permission | When the entity is purged | Shape in the figures |
|---|---|---|---|---|
| Entity | Is a permission given on it | Its own | Deleted | Round corners |
| Field | Does it belong to one entity | That of its entity | Deleted with it | Square corners |
| Dangling field | Must it stay after its entity is purged | READ of the entity it is about | Kept | Square corners with a thick line at the left |
| Relation | Does it only join two entities | Those of both entities | Deleted with either | Two lines |

A field and a dangling field have no permission type ([BEP-1102](../../proposals/BEP-1102-v2-permission-model.md)). Storage backend type, metric preset, metric preset category and data source belong to no other entity, so the figures draw them as entities, but as an exception they have no permission type and are managed with the global permission. A new entity has a permission type. Of the fields, `metric_chart` is read, updated and purged by its creating user and superadmin only. The dangling fields are:

| Dangling field | About | Stored in | State |
|---|---|---|---|
| Audit log | Every entity | Manager DB | Exists |
| Transition history | Every entity with a state | Manager DB | Exists |
| Usage bucket | Resource group | Manager DB | Exists. The code still declares it as a field |
| Session metric, node metric | Session, agent | Metric store | Partial. The query API exists, the collection on Kubernetes does not ([BEP-1097](../../proposals/BEP-1097-v2-metrics.md)) |
| Session log, node log | Session, agent | Log store | Planned ([BEP-1103](../../proposals/BEP-1103-v2-logs.md)) |

- After the entity is purged, a superadmin or a monitor reads its audit logs, transition history and usage buckets through the global search. An audit log can also be read with the READ of another entity it names.
- The metrics of a purged session are also read in the scope of its user, project or domain, with the session READ of that scope.
- The metric and log stores are registered as data sources. Their data is not copied into the manager DB.
- The node log is an exception: only a superadmin or a monitor reads it, because it holds content of other projects.
- The metrics and logs of a kernel are dangling fields of its session. The kernel is a condition of the query.

## The figure of each group has every entity and field

The figures have every entity and field of the API. The parts of an entity that the API does not identify on their own, such as the mounts of a session profile, are not drawn. A field in the same panel as its entity is drawn below it, set in. A field drawn in another panel or figure is named by a small box in the box of its entity. A field every entity has (label, audit log, transition history) is not repeated in each box.

`go run ./tools/figure structure` prints these boxes with their tables, the foreign keys between them and the operations of both APIs as JSON.
An operation is linked to an entity and an action by its name, and one outside the naming rules is written in `api/operations.yaml`. An operation in neither is listed in `unclassified`.
An aggregate is a `search`, and enable and disable are an `update`.

Its `roles` are the bits of each default role on each entity: the role preset seeds (`seeds/manager/role_preset/`), and on each entity with a permission type every bit of the type for `superadmin` and READ for `monitor`.
A model deployment has no permission type: the bits of `deployment` decide it.
The bit USE, the use of an app, is on `session` and `deployment` only. `domain_admin` and `project_admin` have no USE on `session`.
A pair without a bit is left out. A type of a seed that is no permission type is listed in `unclassified`.
`domain_admin` and `project_admin` hold UPDATE on `scope_admin`, which says that the role is the administrator of its scope ([BEP-1102](../../proposals/BEP-1102-v2-permission-model.md)).

The `permissions` of an operation in `operations` are what every request is checked for, as `<entity type>:<bit name>`. The bit names are `read`, `update`, `create`, `soft_delete`, `hard_delete` and `use`.
They are read from the `Requirement()` of the store method that the resolver and the REST handler call. A `References()` that depends on the input is left out.
A `ReadPublic` of a store method that also has a gated call reads what that call needs and is left out; a method with no gated call keeps it as "no permission bit is required".
A call through a type that embeds a store, or through a service, is followed to the store methods called there; when their checks differ, or a `References()` cannot be read, the operation is `unknown`.
A store read that also decides the permission of each row (`ReadNested`, `ReadNestedSessions`, `ReadReadable`) is not settled.
A `candidate` is not confirmed by a request. When the permission cannot be settled, the operation is `unknown` with the reason. The `candidate` of a `ScopeRequirement` or a `ScopeEachRequirement` comes from its one `Op`.
The `candidate` of an operation that calls a store directly may lack a `References()` that cannot be read statically.
A permission every request is checked for that only such code checks is declared by the `AlwaysReferenced()` method of the write (`createSession`: READ of the image).

`requirements` tells, for each of the `permissions` and in their order, what its bit is required on.

| `on` | Meaning |
|---|---|
| `global` | The whole (`GlobalRequirement`) |
| `scope` | The scopes the requirement names (`ScopeRequirement`, `ScopeEachRequirement`, `MembershipRequirement`): those of the request, or ones the store sets (the public scope, the personal project) |
| `target` | The target entities (`SingleRequirement`, `RelationRequirement`, `BulkRequirement`) |
| Empty | The requirements or the calls of one permission differ in this |

`scope_type` is the entity type of the scopes of `scope`. It is empty when the code does not fix it, and for any other `on`.

### Workloads

![Workloads](work.svg)

### Catalog

![Catalog](catalog.svg)

GraphQL and REST create a recipe, read one by id, search them by scope, rename, soft delete, restore and purge one, mark a device of a run configuration as verified or remove the mark, add a revision, make a saved revision current and list the revisions. The "Recipe" box of the overview sums up the deployment preset and the model card of today, which stay entities of their own.

### Organization

![Organization](organization.svg)

- A domain is outermost and has many projects and many users. A project and a user belong to one domain.
- A user becomes a member of a project. A user can be a member of many projects and is not contained in one.
- A role is created for one domain, project or user and applies only inside it. A public role applies to what is public.

### Resources and access

![Resources and access](resource.svg)

A session can use a volume or an ingress only when it is connected to the cluster of the resource group. An ingress belongs to one cluster (`executionEnvironmentId`) and one ingress group (`ingressGroupId`), as an agent belongs to a resource group. A BEP decides where the connection of a volume is recorded.

### Records and settings

![Records and settings](record.svg)

## Five relations hold between the entities

Agree in a BEP before a PR breaks one of these.

| Relation | Where to check |
|---|---|
| A session, a vfolder, a network and a deployment belong to a project. An image belongs to a registry namespace | "Refers to" in the figures, `api/graphql/` |
| A session and a deployment belong to a resource group and do not refer to a cluster. A vfolder refers to a storage volume | "Refers to" in the figures, `api/graphql/` |
| A resource group has at most one cluster, and one cluster is divided into many resource groups. A pair of a cluster and a label value belongs to one resource group only | [BEP-1099](../../proposals/BEP-1099-v2-kubernetes-runtime.md), `migrations/0094_resource_group_clusters.sql`, `internal/store/common/groupcluster` |
| A kernel Pod excludes by name the nodes of its label values whose agent is of another resource group | [BEP-1099](../../proposals/BEP-1099-v2-kubernetes-runtime.md), `internal/runtime/kubernetes` |
| A resource limit or a default does not give access to a resource group. Only the relation to the resource group does | [BEP-1098](../../proposals/BEP-1098-v2-resource-policies.md) |
| The manager api sends no request to a cluster. Only the manager worker does | [BEP-1099](../../proposals/BEP-1099-v2-kubernetes-runtime.md) |
| The GPU and Pod settings of a cluster, the device attribute names included, are on its execution environment | [BEP-1099](../../proposals/BEP-1099-v2-kubernetes-runtime.md) |
| The Kubernetes implementation writes the ext_authz settings and the component token of an authenticated Gateway to the cluster. Only the Kubernetes implementation imports the Envoy Gateway API | [BEP-1099](../../proposals/BEP-1099-v2-kubernetes-runtime.md), `internal/runtime/kubernetes`, `depguard` |
| A periodic job of the Manager worker observes and keeps the ext_authz settings of the authenticated ingresses. It saves the hash of a component token in the DB before it writes the cluster, and checks the lease right before it deletes settings | [BEP-1092](../../proposals/BEP-1092-v2-app-access.md), `internal/worker/periodic/gatewayauth` |
| The address of a deployment app (a route and Services) and the labels of replicas are written through the app address runtime of the execution environment. Only the Kubernetes implementation imports the Gateway API | [BEP-1092](../../proposals/BEP-1092-v2-app-access.md), `internal/worker/environment`, `internal/runtime/kubernetes`, `depguard` |

## Connections in are points, connections out are policies

Creating, getting, searching, updating and deleting an ingress group, linking and unlinking a domain or a project with an ingress group, reading the ingress groups allowed to a domain or a project, searching the domains and projects allowed to an ingress group, creating, getting, searching, updating and deleting an ingress, creating an ingress frontend of a deployment, reading ingress frontends, and creating, reading and purging the access tokens of an ingress frontend are in the API. Writing a deployment also makes and removes its ingress frontend. When a session ends, the worker deletes its ingress frontends or marks them releasing. No API makes one of a session app yet. The rest of this structure is planned. BEPs decide the details.

| Name | Group | Decides |
|---|---|---|
| ingress | Resources | The point where the app requests from outside enter a cluster. Its kind selects the implementation |
| ingress group | Resources | The ingresses of one purpose, such as public or internal. Domains and projects get access to it |
| route | Workloads. An attribute of a session or a deployment | The path from an ingress to one session or deployment |
| egress policy | Organization | Where the sessions of a domain, a project or a user may connect to outside |

- A cluster can have several ingresses. An ingress group has at most one ingress in each cluster, so the cluster of the resource group and the ingress group decide the ingress.
- The name of an implementation (Envoy, Cilium) is not the name of an entity.
- With several egress policies, a session connects only where all of them allow. A session only narrows the range.
- How far egress can be limited differs by cluster. A cluster shows the level it supports, and a session is placed only on a cluster that supports the level its policies require.

## A session gets its image after its volumes are ready

![The start of a session](session.svg)

- The placement picks an agent by the limits, the free resources and the architecture (`FindAgents`), and for a GPU request by the free devices of each device model. It does not check whether the volume of a vfolder is ready in the cluster.
- The preparation waits until the PVC is `Bound`. After 10 minutes by default (`DefaultWaitTimeout`) the session ends with the reason.
- The cluster pulls the image after the Pod is created.

## The code is split into five layers

![Code layers of the API server](code/api-server.svg)

![Code layers of the worker](code/worker.svg)

The boxes and the lines of each layer are in the figures of [assembly](code/assembly.svg), [entry](code/entry.svg), [operation](code/operation.svg), [implementation](code/implementation.svg), [shared](code/shared.svg), [Storage Proxy](code/storage-proxy.svg) and [test tools](code/test-tools.svg). The rules of the layers are in [BEP-1107](../../proposals/BEP-1107-v2-code-layers.md). A solid line is an import of the code files; an import only a test file has gets no line. A dotted line shows only a port call of a box in the entry or operation layer, to what the assembly code puts in the port now. Port calls of the implementation layer, and calls to a box that already has a solid line, are not drawn. The packages of a box are listed in `code/<layer>.yaml`. The kernel entrypoint, the static binary of a kernel container, is a box of the assembly layer that no server uses.

`internal/servicedef`, which reads the service definitions of an image for the kernel entrypoint, is in none of the three servers, so its box lists no server.

## Each part has its documents and checks

Go through the row of the part you change from the left: whether it differs from the design, whether it follows the code rules, whether the checks pass.

| Part | Design | Code rules | Checks |
|---|---|---|---|
| Entity or relation | The questions of the groups and the table of the relations | [domain](../../internal/domain/AGENTS.md), [migrations](../../migrations/AGENTS.md) | `tools/figure`, `siblingimport` |
| Component and connection | [BEP-1084](../../proposals/BEP-1084-v2-architecture.md), [BEP-1099](../../proposals/BEP-1099-v2-kubernetes-runtime.md) | [internal](../../internal/AGENTS.md) | `depguard` |
| Code layer and import | [BEP-1107](../../proposals/BEP-1107-v2-code-layers.md), the figures of `code/*.yaml` | "Layers" of [internal](../../internal/AGENTS.md) | `depguard`, `layerimport`, `siblingimport` |
| API | [BEP-1086](../../proposals/BEP-1086-v2-api.md) | [api](../../api/AGENTS.md), [graphql](../../api/graphql/AGENTS.md) | `tools/apischema` |
| Permission | [BEP-1102](../../proposals/BEP-1102-v2-permission-model.md) | [rbac](../../internal/store/api/rbac/AGENTS.md) | The test of the permission types (`internal/domain/permission`). Who may do what is checked in review |
| State transition and worker | [BEP-1087](../../proposals/BEP-1087-v2-worker.md), [BEP-1095](../../proposals/BEP-1095-v2-transition-history.md) | [reconcile](../../internal/reconcile/AGENTS.md) | `depguard`, `goroutine` |
| Deployment | [BEP-1104](../../proposals/BEP-1104-v2-deployment-layers.md) | [reconcile](../../internal/reconcile/AGENTS.md) | None. Checked in review |
| Storage | [BEP-1100](../../proposals/BEP-1100-v2-storage-proxy.md) | "Storage proxy" of [internal](../../internal/AGENTS.md) | `depguard` |
| App access | [BEP-1092](../../proposals/BEP-1092-v2-app-access.md) | None | None. Checked in review |

[REVIEW.md](../../REVIEW.md) has the criteria of a review finding.

## A person checks what the checks cannot find

| Difference | How it is found |
|---|---|
| A type of the API that implements `Node` is in no figure | `go run ./tools/figure` fails |
| A type, a reference or a state name of a figure is not in the schema | `go run ./tools/figure` fails |
| The schema gets a type that is planned in a figure. Only for a box with a `type` | `go run ./tools/figure` fails |
| A line goes up, or to a panel that is not right beside | `go run ./tools/figure` fails |
| One type is in two groups, or has two states or kinds | `go run ./tools/figure` fails |
| The API gets a reference to a group the type may not depend on. Only between types that the data names, for a field that holds one object or an `XId` named after a type | `go run ./tools/figure` fails |
| A type with a `fieldId` is not drawn as a field | `go run ./tools/figure` fails |
| An entity is in a group whose question does not fit | Compare with the questions above in review |
| A dangling field is drawn as another kind | Compare with the table of the kinds above in review |
| The migrations do not have a table of a box | `go run ./tools/figure` fails |
| An operation of `api/operations.yaml` is not in the schema, or the naming rules give the same | `go run ./tools/figure` fails |
| The data changed and the committed figures were not drawn again | The check of the diff after `go generate` in CI fails |
| The SVG of a new figure is not committed, or the SVG of a removed one stays | Compare the files of the PR in review |
| A new relation, or an entity in the REST API only, is in no figure | Compare with the API of the PR in review |
| The order of a flow or a text differs from the code | Compare with the code in review |
| A "Current" cell of the goal table of BEP-1107 differs from the code | Compare with the code in review |
