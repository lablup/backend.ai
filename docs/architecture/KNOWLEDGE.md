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
  - docs/architecture/data-kinds.yaml
  - docs/architecture/field-permission.yaml
  - docs/architecture/ingress.yaml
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
  at: 2027-01-03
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
- Inside a group, what groups others depends on them: a resource group on its agents, a storage group on its volumes, an ingress gateway group on its ingress gateways.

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
| Only in Backend.AI | None | Project, policy, resource group, storage group, ingress gateway group | Only the row is deleted |
| Backend.AI makes the real thing outside | "Makes outside" | Session, vfolder, network | The real thing is deleted too. The directory of a vfolder registered with an existing path (`unmanaged_path`) stays |
| It exists outside and is only registered | The "External" area | Cluster, agent, storage volume, image, container registry | Only the registration is deleted; the real thing stays |

## Data is an entity, a field, a dangling field or a relation

A kind follows from which entity's permission is needed to handle the data.

| Kind | Question | Permission | Shape in the figures |
|---|---|---|---|
| Relation | Does handling it need the permission of both entities | Those of both entities | Two lines |
| Entity | Is a permission given on it | Its own | Round corners |
| Field | Does the permission of one entity decide it, and is the parent entity of one type | READ and UPDATE of the parent entity | Square corners |
| Dangling field | Is it a field whose table can hold the fields of several entity types | READ and UPDATE of the parent entity of the row | Square corners with a thick line at the left |

![The order that decides the kind of data](data-kinds.svg)

- **Relation**: joining the two entities affects both. The READ of an entity that a create refers to does not count as a permission of both. The rule is to ask the same bit of both sides; the table below lists the operations that differ now.
- **Entity**: the unit a role or a share gives a permission on.
- **Field**: who may handle the parent entity may handle the field. It is a column or a row of its own table. A field of a field is decided at the topmost entity.
- **Dangling field**: a kind of field. A row has one parent entity, as a field has. The table does not fix the type of the parent entity; each row records it. For metrics and logs, the store takes the place of the table.

| Relation that differs from the rule | Decided now by |
|---|---|
| Designated agent | UPDATE of the deployment and READ of the agent |
| Removing, enabling and disabling an idle checker binding | SOFT_DELETE of the scope it applies to |
| Excluding a session from an idle checker and including it again | UPDATE of the session |
| Policy and defaults per resource group | Global UPDATE of the resource policy type |
| Policy and defaults per storage group | Global UPDATE of the storage group type |
| Linking and unlinking a domain or a project with an ingress gateway group | Global CREATE and SOFT_DELETE of the ingress gateway group type |

Whether data stays after its entity is purged does not decide the kind. An audit log stays and a label is deleted with its entity, and both are dangling fields.

### Own, govern, belong to and refer to are different

| Term | Between | Meaning | Example |
|---|---|---|---|
| own | A scope and an entity | The scope has the entity | The user a vfolder is shared to, and the vfolder |
| govern | A scope and a scope | The roles of the scope reach the entities the other owns | Domain and project |
| created in (`created_in`) | A scope and an entity | The create of the entity records own and govern together | Project and session, resource group and agent |
| belong to | A field and its parent entity | The permission of the parent entity decides the field | Kernel and session |
| refer to | An entity or a field, and another entity | It only names the other. No permission applies | Session and resource group, deployment and domain |

- The permission graph records own and govern ([BEP-1077](../../proposals/BEP-1077-project-scoped-ownership.md)). A share records a capped own only. A relation records a govern of one side and an own of the other, both capped at READ.
- A field is not in the permission graph. The entity it belongs to is its parent entity; own and owner are not used for a field.
- A foreign key alone does not tell created_in from a reference. A deployment has a foreign key to a domain, but it is created in the project and the user. The roles of the domain reach it through the project the domain governs.
- A resource that several projects share is created only in the entity that groups it. A project or a domain reads it through the relation to that entity. An agent is created in a resource group, and an ingress gateway in an ingress gateway group.
- A permission from a relation reaches only the grouping entity and the resources in it. An entity of a user that runs on a resource is created in the resource, not in the grouping entity, where the other related projects would read it. An ingress is created in an ingress gateway.
- A superadmin and a monitor read an entity whatever it is created in. Do not add global for the reads of an administrator.

### Being in a project does not make a field

A session and a vfolder are in a project, but they are entities. A project is a scope a permission applies to, and the bits of the type `session` or `vfolder` decide, not those of the project. Who may update a project may not handle its sessions for that reason. A kernel is a field because the bits of `session` decide it.

These do not make an entity either:

| Not a reason | Field that has it |
|---|---|
| It has an id, a table and an API of its own | Ingress access token, SSH key |
| It has a state or a real thing outside | Kernel, ingress frontend |
| Its parent entity can be of several types | Label, audit log. Dangling fields |
| Only some users may have it | Ingress access token. The field path limits it |

### The READ and UPDATE of the parent entity decide a field

![How the permission of a field is decided](field-permission.svg)

- A read of a field needs the READ of the parent entity. Creating, updating and deleting a field changes the parent entity, so it needs the UPDATE. These operations differ now:
  - Deleting an auto scaling rule: HARD_DELETE of the parent entity
  - Adding and removing an image alias: global UPDATE of the image type
  - Reading a startup script by id and reading its revisions: UPDATE of the user
  - Using the apps of a session or a deployment: UPDATE of the ingress
  - `metric_chart`: only its creating user and a superadmin pass
  - Node log: only a superadmin and a monitor read it
- The READ and UPDATE of a role or a share are to be limited by field paths ([BEP-1077](../../proposals/BEP-1077-project-scoped-ownership.md)). With no path, they apply to every field. The tables for the paths exist, but a decision counts only the permissions on every field, so a permission limited by a path allows nothing now.
- Do not add a permission kind for a field.

### The kinds at the border

| Data | Kind | Reason |
|---|---|---|
| Session, vfolder | Entity | A permission of its own type is given apart from that of the project, and each one is shared |
| Role and user | Relation | It needs the permission of the role and of the user |
| Audit log, transition history, label | Dangling field | It can belong to an entity of any type. One for each row |
| Metric, log | Dangling field | One store holds the data of sessions, deployments and agents. The READ of a deployment decides the reads of that deployment. A read in a project, a user or a domain is decided by the session READ of that scope, so the scope is no parent entity |
| Usage bucket | Dangling field | What a domain, a project or a user used in a resource group. A read checks only the READ of the resource group now |
| Kernel | Field | The permission of the session decides it |
| Ingress | Entity | The permission to open an app is given apart from changing the session or the deployment |
| Ingress access login (`ingress_access_login`) | Field | It always belongs to an ingress. The UPDATE of the ingress decides it. It refers to a login session too, but needs no permission of it, so it is no relation |

When a user without a permission on the parent entity must get one on a single row, change the field to an entity. An ingress is an example: one of several apps of a session must be shareable alone, so it is an entity, and the access login is a field of the ingress.

### An ingress is the entity that opens one app

![What an ingress belongs to and its permission](ingress.svg)

| Name | Kind | Meaning | Relations |
|---|---|---|---|
| Ingress gateway group | Entity | Purpose, network, domain, ports, allowed IPs. The access of a domain and a project is a relation to it | Created in global |
| Ingress gateway | Entity | The shared entrance of one cluster. A Gateway of Kubernetes | Created in the ingress gateway group. Refers to one cluster |
| Ingress | Entity | The unit that opens one app of a session or a deployment | Created in the project, the user and the ingress gateway. Refers to the session or the deployment |
| Ingress backend | Field | The app or port that receives requests. One per ingress | Belongs to the ingress |
| Ingress frontend | Field | One address. An HTTPRoute of Kubernetes, and a second one for the previous address until the new one is applied. At most one per ingress gateway group | Belongs to the ingress. Refers to the ingress gateway group |
| Ingress access token, ingress access login | Field | The access of a program and of a browser. A token is valid at every address of the ingress | Belongs to the ingress. A personal token refers to its user, and an access login to the login session and the frontend of the address logged in at |

| Operation | Permission it needs |
|---|---|
| Create | Ingress CREATE of the project, UPDATE of the session or the deployment, and access to the group for both the domain and the project. When it is created with the session or the deployment, the CREATE of that takes the place of the UPDATE |
| Read | Ingress READ |
| Open the app, add and change an address, issue and delete a token | Ingress UPDATE |
| Delete | Ingress HARD_DELETE |

An address of a public group and a TCP app are reached without a check of the permission or a token. The IP allow list and the authentication of the app limit a TCP app.

- The default roles of project admin, domain admin and the user themselves have every permission on an ingress. A project member has CREATE only, and handles their own ingresses with the role of the user. The user of an ingress is the user of the session or the deployment, not its creator.
- A share of a session or a deployment does not apply to its ingresses. An ingress is shared on its own and limited by a cap. The sharing screen shows a session or a deployment with its ingresses.
- Because an ingress is created in an ingress gateway, an administrator with a role on the ingress gateway or its group reads, updates and deletes the ingress as far as the role allows. A role of this scope cannot be made yet.
- An ingress is created in no wider scope than the ingress gateway. It is not created in the ingress gateway group: the roles of every project with access to the group would read the ingresses of each other.
- The ingress gateway refers to the cluster. An ingress and its fields do not store a cluster.
- The ingress gateway group of a frontend and the cluster of the target decide the ingress gateway an ingress is created in. The same transaction updates it when a frontend is added or removed, its group changes, an ingress gateway is registered or deleted, or the cluster of the resource group changes. Until a previous address is closed, the ingress stays created in the previous ingress gateway too.

Ingresses are read in the scope of a session, a deployment, a project, an ingress gateway group or an ingress gateway. After the READ of the scope is checked, the list holds only the ingresses the requesting user has READ on. Unlinking a domain or a project from an ingress gateway group keeps the existing ingresses, and they stay readable.

| Information | Permission | After the unlink |
|---|---|---|
| App name or port, address, state, failure reason, name, purpose and network of the ingress gateway group, and id, kind and cluster of the ingress gateway in use | Ingress READ | Read |
| Ingress gateway list of a domain, a project or an ingress gateway group | Ingress gateway READ in that scope | Left out of the list of the domain or the project |
| Gateway and settings of an ingress gateway | Ingress gateway READ | Not read, unless another path gives the READ |

This structure is partly implemented. An ingress entity exists, and each ingress backend and frontend refers to one. Access tokens and access logins refer to it too. The read of one ingress decides the READ of the ingress and answers its addresses. The APIs that issue, read and purge access tokens decide the permission of the ingress too, and a personal issue records the requester; the APIs that add an address to an ingress, change or release one and move it to another ingress gateway group decide the UPDATE of the ingress, and those that get or search a frontend directly decide the READ of the ingress; a search decides the READ of its scope too. An ingress is created after its deployment with its addresses by the UPDATE of the deployment and the CREATE of an ingress in its project. An existing session gets the ingress of one HTTP app through `createSessionIngress`, by the UPDATE of the session and the CREATE of an ingress in its project; an address is added, changed, moved and released for sessions and deployments. The API that deletes an ingress decides the HARD_DELETE of the ingress and takes those of sessions and of deployments. It releases every address, and the ingress is deleted once the worker has closed them, at once when it has none.

| Name in this document | API type now | Table now | Table after the change |
|---|---|---|---|
| Ingress gateway group | `IngressGatewayGroup` | `ingress_gateway_groups` | Same |
| Ingress gateway | `IngressGateway` | `ingress_gateways` | Same |
| Ingress | `Ingress` | `ingresses` | Same |
| Ingress backend | None | `ingress_backends` | Same |
| Ingress frontend | `IngressFrontend` | `ingress_frontends` | Same |
| Ingress access token | `IngressAccessToken` | `ingress_access_tokens` | Same |
| Access to an ingress gateway group | `DomainIngressGatewayGroup`, `ProjectIngressGatewayGroup` | `entity_ingress_gateway_group_relations` | Same |

### Permission type exceptions, and data kept after a purge

A field and a dangling field have no permission type ([BEP-1102](../../proposals/BEP-1102-v2-permission-model.md)). Storage backend type, metric preset, metric preset category and data source are no field of another entity, so the figures draw them as entities, but as an exception they have no permission type and are managed with the global permission. A model deployment has no permission type either; the bits of `deployment` decide it. The global settings (`GlobalSettings`) are neither an entity nor a field, but the figures draw them in the shape of an entity, and they have no permission type. A new entity has a permission type. Of the fields, `metric_chart` is read, updated and purged by its creating user and superadmin only. The data kept after its entity is purged is:

| Data | Parent entity | Stored in | State |
|---|---|---|---|
| Audit log | Every entity | Manager DB | Exists |
| Transition history | Every entity with a state | Manager DB | Exists |
| Usage bucket | Domain, project, user, resource group | Manager DB | Exists. The code still declares it as a field |
| Session metric, node metric | Session and deployment, agent | Metric store | Partial. The query API exists, Kubernetes collection only on the local stack when turned on (CPU, memory, network and disk of sessions, and CPU, memory, file system and disk of nodes, the metrics a kernel sends over OTLP, the GPU metrics of a node with a dcgm-exporter, and those of the inference engines of replica sessions) ([BEP-1097](../../proposals/BEP-1097-v2-metrics.md)) |
| Session log | Session and deployment | Log store. The stored output in the database for a session migrated from v1 | Exists ([BEP-1103](../../proposals/BEP-1103-v2-logs.md)) |
| Node log | Agent | Log store | Planned ([BEP-1103](../../proposals/BEP-1103-v2-logs.md)) |

- After the entity is purged, a superadmin or a monitor reads its audit logs, transition history and usage buckets through the global search. The parent entity of an audit log is the target of the operation, and it can also be read with the READ of another entity it names.
- The metrics of a purged session are also read in the scope of the user, project or domain it was created in, with the session READ of that scope.
- The metric and log stores are registered as data sources. Their data is not copied into the manager DB. A session log query reads every registered log data source, as the data source of a node at the time a session ran is not stored. A query of one session with stored output (`kernels.container_log`, sessions migrated from v1) returns that output and reads no log data source.
- The node log is an exception: only a superadmin or a monitor reads it, because it holds content of other projects.
- The metrics and logs of a kernel are dangling fields of its session. The kernel is a condition of the query, and a query of the logs of one session reads its main kernel by default, from the creation of the session.

## The figure of each group has every entity and field

The figures have every entity and field of the API. The parts of an entity that the API does not identify on their own, such as the mounts of a session profile, are not drawn. A field in the same panel as its parent entity is drawn below it, set in. A field drawn in another panel or figure is named by a small box in the box of its entity. A field every entity has (label, audit log, transition history) is not repeated in each box.

`go run ./tools/figure structure` prints these boxes with their tables, the foreign keys between them and the operations of both APIs as JSON. The box ids `ingress` and `ingress_group` of the overview and the resource figure name the ingress gateway and the ingress gateway group: an id does not change with a name.
An operation is linked to an entity and an action by its name, and one outside the naming rules is written in `api/operations.yaml`. An operation in neither is listed in `unclassified`.
An aggregate is a `search`, and enable and disable are an `update`.
Reading the Go code of the repository takes most of the time of the command, so a new test of its output on the repository is a helper of `TestStructureOfTheRepository` and does not run the command again. A build with `-race` leaves that test out.

Its `roles` are the bits of each default role on each entity: the role preset seeds (`seeds/manager/role_preset/`), and on each entity with a permission type every bit for `superadmin` and READ for `monitor`.
A model deployment has no permission type: the bits of `deployment` decide it.
A pair without a bit is left out. A type of a seed that is no permission type is listed in `unclassified`.
`domain_admin` and `project_admin` hold UPDATE on `scope_admin`, which says that the role is the administrator of its scope ([BEP-1102](../../proposals/BEP-1102-v2-permission-model.md)).

The `permissions` of an operation in `operations` are what every request is checked for, as `<entity type>:<bit name>`. The bit names are `read`, `update`, `create`, `soft_delete` and `hard_delete`.
They are read from the `Requirement()` of the store method that the resolver and the REST handler call. A `References()` that depends on the input is left out.
A `ReadPublic` of a store method that also has a gated call reads what that call needs and is left out; a method with no gated call keeps it as "no permission bit is required".
A call through a type that embeds a store, or through a service, is followed to the store methods called there; when their checks differ, or a `References()` cannot be read, the operation is `unknown`.
A store read that also decides the permission of each row (`ReadNested`, `ReadNestedSessions`, `ReadNestedReadable`, `ReadReadable`, `Authorize` with `Candidates()`) is not settled. An `Authorize` with no `Candidates()` takes the permission of its `Requirement` alone.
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

[BEP-1110](../../proposals/BEP-1110-v2-runtime-interface.md) replaces the session of a replica with a Pod of a Deployment. It also replaces the replica session rules of [BEP-1099](../../proposals/BEP-1099-v2-kubernetes-runtime.md). A deployment of a Kubernetes execution environment runs each replica group as one Deployment, and the Manager worker records its replicas from the Pods it observes. A group that ran as sessions is moved: its sessions end as the replicas of the Deployment get ready. A deployment that designates agents or has replicas of several containers does not start and shows why. A deployment of any other environment makes one session for each replica.

### Catalog

![Catalog](catalog.svg)

GraphQL and REST create a recipe, read one by id, search them by scope, rename, soft delete, restore and purge one, mark a device of a run configuration as verified or remove the mark, add a revision, make a saved revision current and list the revisions. The "Recipe" box of the overview sums up the deployment preset and the model card of today, which stay entities of their own.

### Organization

![Organization](organization.svg)

- A domain is outermost and has many projects and many users. A project and a user belong to one domain.
- A user becomes a member of a project. A user can be a member of many projects and is not contained in one.
- A role is created for one domain, project or user and applies only inside it. A public role applies to what is public.
- A chat connection is a field of its user, who alone reads, creates, changes and deletes it. A request that acts as another user is rejected.

### Resources and access

![Resources and access](resource.svg)

A resource group, a storage group and an ingress gateway group are all tied to clusters. The tie to a cluster is on the agent, the volume and the ingress gateway, not on what groups them. Only a resource group has one cluster of its own.

| Groups | Grouped | Tie to a cluster |
|---|---|---|
| Resource group | Agent | One per agent. One per resource group too |
| Ingress gateway group | Ingress gateway | One per ingress gateway. At most one ingress gateway per cluster in a group |
| Storage group | Volume | Not recorded yet. It goes on the volume, and a BEP decides the details |

A session can use only the volumes and ingress gateways tied to the cluster of its resource group. Whether a volume is tied is not checked yet. An ingress gateway that sends requests to several clusters is not a goal now.

### Records and settings

![Records and settings](record.svg)

The global settings (`GlobalSettings`, [BEP-1108](../../proposals/BEP-1108-v2-global-settings.md)) are one for the installation and have no permission type. Signed-in users read them and a superadmin updates them.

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
| Every Manager worker watches every cluster and only reads. A cache may be behind, so a running or terminating kernel, or a replica, that it does not have ends only after a direct read of the kube API, and a deleted replica group is recorded as gone only after such a read finds no Deployment, ReplicaSet or replica Pod. The holder of the environment lease alone keeps the pull Secrets and the NetworkPolicies | [BEP-1099](../../proposals/BEP-1099-v2-kubernetes-runtime.md), `internal/worker/environment`, `internal/runtime/kubernetes` |
| The number of replicas of a Deployment is written only through the `scale` subresource; the apply of a replica group leaves it | [BEP-1110](../../proposals/BEP-1110-v2-runtime-interface.md), [BEP-1099](../../proposals/BEP-1099-v2-kubernetes-runtime.md), `internal/runtime/kubernetes` |
| What one run of a session shares (the PodGroup and the session policy) is deleted by `ReleaseSession` after the last kernel of the run ended, not by the termination of a kernel. The preparation of the main kernel marks both with its run | [BEP-1099](../../proposals/BEP-1099-v2-kubernetes-runtime.md), `internal/runtime/kubernetes` |
| A network is created and repaired by one `Apply` of the execution environment, which also reverts a change made in the cluster | [BEP-1099](../../proposals/BEP-1099-v2-kubernetes-runtime.md), `internal/runtime/contracttest` |
| The allowed scope `project` of a network also admits the replica Pods of the project. A replica Pod is in no network, so the scope opens no connection to it | [BEP-1099](../../proposals/BEP-1099-v2-kubernetes-runtime.md), `internal/runtime/kubernetes` |
| The start and stop of an app run the command of the kernel entrypoint in the kernel Pod through `pods/exec`. These calls have a limit apart from creating and observing kernels, and the answer of the kernel is not trusted | [BEP-1099](../../proposals/BEP-1099-v2-kubernetes-runtime.md), `internal/runtime/kubernetes`, `internal/worker/environment` |
| The GPU and Pod settings of a cluster, the device attribute names included, are on its execution environment | [BEP-1099](../../proposals/BEP-1099-v2-kubernetes-runtime.md) |
| The Kubernetes implementation writes the ext_authz settings and the component token of an authenticated Gateway to the cluster. Only the Kubernetes implementation imports the Envoy Gateway API | [BEP-1099](../../proposals/BEP-1099-v2-kubernetes-runtime.md), `internal/runtime/kubernetes`, `depguard` |
| A periodic job of the Manager worker observes and keeps the ext_authz settings of the authenticated ingress gateways. It saves the hash of a component token in the DB before it writes the cluster, and checks the lease right before it deletes settings | [BEP-1092](../../proposals/BEP-1092-v2-app-access.md), `internal/worker/periodic/gatewayauth` |
| A periodic job of the Manager worker deletes the access logins whose code expired without becoming an app cookie and those of ended login sessions | [BEP-1092](../../proposals/BEP-1092-v2-app-access.md), `internal/worker/periodic/accesslogin` |
| A periodic job of the Manager worker writes where the Collector of each Kubernetes cluster sends the metrics of each node, to a Secret, and restarts the Collector when it changes. A cluster is taken to have one execution environment | [BEP-1097](../../proposals/BEP-1097-v2-metrics.md), `internal/worker/periodic/metricroutes` |
| A periodic job of the Manager worker completes the content of the deployment revisions made before a revision held it | [BEP-1110](../../proposals/BEP-1110-v2-runtime-interface.md), `internal/worker/periodic/revisioncontent` |
| A periodic job of the Manager worker observes the replicas of the replica groups that an environment runs, and records their state, health and allocations | [BEP-1110](../../proposals/BEP-1110-v2-runtime-interface.md), `internal/worker/periodic/observedreplicagroup` |
| The address of a deployment app (an HTTPRoute and Services) and the labels of replicas are written through the app address runtime of the execution environment. Only the Kubernetes implementation imports the Gateway API | [BEP-1092](../../proposals/BEP-1092-v2-app-access.md), `internal/worker/environment`, `internal/runtime/kubernetes`, `depguard` |

## Connections in are points, connections out are policies

Creating, getting, searching, updating and deleting an ingress gateway group, linking and unlinking a domain or a project with an ingress gateway group, reading the ingress gateway groups allowed to a domain or a project, searching the domains and projects allowed to an ingress gateway group, creating, getting, searching, updating and deleting an ingress gateway, creating, updating, moving to another ingress gateway group and releasing an ingress frontend of a session or a deployment, reading ingress frontends, and creating, reading and purging ingress access tokens are in the API. Creating, adding and removing a component of, getting, searching, terminating and purging a deployment group are in the API. Writing a deployment also makes and removes its ingress frontend. When a session ends, the worker deletes its ingress frontends or marks them releasing. The worker writes the pending ingress frontends of the sessions whose main kernel runs to Kubernetes. Creating a session makes the ingress frontends of its apps, and the API creates the ingress of one HTTP app of an existing session, on a request to create it or to start the app. Each ingress backend has an ingress entity, read one at a time by id. Ingresses are searched in a session, a deployment, a project, an ingress gateway group, an ingress gateway and as a whole, and deleted one at a time. The rest of this structure is planned. BEPs decide the details.

| Name | Group | Decides |
|---|---|---|
| ingress gateway | Resources | The point where the app requests from outside enter a cluster. Its kind selects the implementation |
| ingress gateway group | Resources | The ingress gateways of one purpose, such as public or internal. The access of a domain and a project is a relation to it |
| ingress | Workloads | The unit that opens one app of a session or a deployment. It has one backend that receives requests and several frontends, its addresses |
| egress policy | Organization | Where the sessions of a domain, a project or a user may connect to outside |

The API records the start and stop of a session app as requests and reads them. The worker passes each request to the kernel and saves the result and the reason of a failure on it. It handles the requests of one kernel and app one at a time, and tries a kernel it cannot reach again for a set period.

- A cluster can have several ingress gateways. An ingress gateway group has at most one ingress gateway in each cluster, so the cluster of the resource group and the ingress gateway group decide the ingress gateway.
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

The boxes and the lines of each layer are in the figures of [assembly](code/assembly.svg), [entry](code/entry.svg), [operation](code/operation.svg), [implementation](code/implementation.svg), [shared](code/shared.svg), [Storage Proxy](code/storage-proxy.svg) and [test tools](code/test-tools.svg). The rules of the layers are in [BEP-1107](../../proposals/BEP-1107-v2-code-layers.md). A solid line is an import of the code files; an import only a test file has gets no line: `test_imports` of a box lists what its test files may also import. A dotted line shows only a port call of a box in the entry or operation layer, to what the assembly code puts in the port now. Port calls of the implementation layer, and calls to a box that already has a solid line, are not drawn. The packages of a box are listed in `code/<layer>.yaml`. The kernel entrypoint, the static binary of a kernel container, is a box of the assembly layer that no server uses.

The parsing of service definitions that the kernel entrypoint uses is in `internal/domain/kernelentrypoint/servicedef`, in the entity domain box.

The query and the answer of a log store are in `internal/domain/logquery`, in the shared domain box, so the packages of several entities import it. The VictoriaLogs plugin that answers it is `internal/datasourceplugin/victorialogs`, in the box of the implementations to move; it matches the contained text of a query with a substring filter.

The content of one container that a session and a deployment share is in `internal/domain/container`, in the shared domain box. The values of a replica group that an execution environment takes and answers are in `internal/domain/replicagroup`, in the shared domain box.

The values of a session profile and the rule of the mount destinations are in `internal/domain/sessionvalues`, in the shared domain box, so `domain/session` and the shared store `internal/store/common/sessionprofile`, which reads the profiles, both import them.

The writing of the address of an app that Machines share is in `internal/worker/appwrite`, in the Machine box.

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
| Storage | [BEP-1100](../../proposals/BEP-1100-v2-storage-proxy.md) | [storageproxy](../../internal/storageproxy/AGENTS.md) | `depguard` |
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
| A text of a `sketch` is wider than its box, a part is outside the figure, or a line has a command other than M, H and V | `go run ./tools/figure` fails |
| An operation of `api/operations.yaml` is not in the schema, or the naming rules give the same | `go run ./tools/figure` fails |
| The data changed and the committed figures were not drawn again | The check of the diff after `go generate` in CI fails |
| The SVG of a new figure is not committed, or the SVG of a removed one stays | Compare the files of the PR in review |
| A new relation, or an entity in the REST API only, is in no figure | Compare with the API of the PR in review |
| The order of a flow or a text differs from the code | Compare with the code in review |
| A "Current" cell of the goal table of BEP-1107 differs from the code | Compare with the code in review |
