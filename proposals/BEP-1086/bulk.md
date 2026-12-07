<!-- context-for-ai
type: detail-doc
parent: BEP-1086 (v2 API)
scope: Request, gate and response of partial bulk update, soft delete, restore, purge, bulk get, bulk create and full replace
depends-on: [operations.md]
-->

# BEP-1086: bulk

## Design

### partial bulk request and response

![partial bulk request and response](partial-bulk.svg)

partial bulk is a write that answers per item. Every entity that has the single-entity operation provides update, soft delete, restore and purge. An item failure goes into `failed` and is not an error response, and the status code is the same when every item fails, so the client checks `failed`.

| Operation | REST | Input |
|---|---|---|
| update | `POST /v2/<entity>/partial-bulk-update` | `items`: id and update input |
| soft delete | `POST /v2/<entity>/partial-bulk-delete` | `ids` |
| restore | `POST /v2/<entity>/partial-bulk-restore` | `ids` |
| purge | `POST /v2/<entity>/partial-bulk-purge` | `ids` |
| GQL | `partialBulk<Operation><Entity>`. The gate checks the permission, so there is no `admin` prefix | Same input as REST |
| Item count | At most 100. An empty list and a duplicate id are rejected | |
| Response | `successes` (processed entities), `failed` (id and message) | 200 when handled synchronously, 202 for purge that changes `desired_state` to `purged` |

### bulk get

GQL and REST read several entities at once in different ways.

| Layer | Rule |
|---|---|
| GQL | `nodes(ids)`. At most 100. Keeps the input order, and an id that is missing or unreadable is null |
| REST | The id `in` filter of search. REST bulk get is added when it is needed |

### bulk create

Not every entity provides bulk create. Only an entity that meets one of the requirements and all of the conditions below is a target.

| Kind | Criterion |
|---|---|
| Requirement (at least one) | A user enters several at once |
| | They have meaning only when created together |
| | The screen attaches or detaches several to one parent (folder, scope, role) at once |
| | A measurement shows that repeating the single operation is slow |
| Condition (all) | Finishes with a DB write inside the request. An external call records its intent and a worker makes it, and a large volume is an asynchronous job |
| | Sending it again creates no duplicate. For an entity with no unique value, design the way to block duplicates first when the entity is moved, and the candidate is a key the client makes per item |

The current targets are below, and more are added when a requirement that meets the criterion appears.

| Item | Rule |
|---|---|
| Targets | user, project, session, vfolder, deployment, auto mount, role permission, role preset permission |
| auto mount | Whether it is a relation or a row with its own id is fixed when the entity is moved |
| REST | `POST /v2/<entity>/partial-bulk-create`. `items` is at most 100 |
| GQL | `partialBulkCreate<Entity>(input: { items })`. The prefix follows the single-entity create |
| session | Takes `items` instead of `count` |
| Response | `successes` (created entities), `failed` (`index` and message). `failed` of the other bulk operations is id and message |
| A group that has meaning only when created together | atomic (`AtomicBulk`) |

### gate and transaction

![atomic and partial](bulk-kinds.svg)

The gate of update, soft delete, restore and purge decides per entity, and denied items go into `failed` while the rest proceed. There is a savepoint per item, so the failure of one item does not roll back the writes of the others. A write without a failure channel is atomic and uses `AtomicBulk` in the name.

| Kind | Rule |
|---|---|
| partial | Has a `failed` channel. `PartialBulk` in the name |
| atomic | No `failed` channel. `AtomicBulk` in the name, and if any item fails everything is rolled back |
| Full replace (replace) | Only for role permission and role preset permission, and atomic. The way to block concurrent edits is decided when the role is moved |
| Name | After the access prefix. The rest is the single-entity name as is, no plural |
| gate of create | The entity to create does not exist yet, so it uses the scope-shaped gate (the gate table of `auth.md`). The create permission is decided for each scope an item names, and if any is denied the whole request is denied. After it passes, an item failure goes into `failed` |
