<!-- context-for-ai
type: detail-doc
parent: BEP-1086 (v2 API)
scope: create, get, admin search, scoped search, update, soft delete, restore, purge, requested fields, nested filters
depends-on: []
-->

# BEP-1086: Standard operations

## Design

### Single-entity operations

![Single-entity operations and gate](single-ops.svg)

A single-entity operation targets an entity by id, so it takes no scope. An update input leaves omitted fields unchanged and clears a field sent as `null`. Operations that differ only in permission stay one operation and the gate checks the permission, and the `admin` prefix goes only on the scope-less form of an operation that takes a scope (search without a scope, create of an entity that has no owning scope).

| Operation | REST | Response |
|---|---|---|
| create | `POST /v2/<entity>` | Entity |
| get | `GET /v2/<entity>/{id}` | Entity |
| update | `PATCH /v2/<entity>/{id}` | Entity |
| soft delete | `POST /v2/<entity>/{id}/delete` | Entity |
| restore | `POST /v2/<entity>/{id}/restore` | Entity |
| purge | `POST /v2/<entity>/{id}/purge` | The deletion lifecycle table below |
| lookup | Not provided. Reading by name also uses search | |

### search

![Two kinds of search and pagination](search.svg)

search is of two kinds, admin and scoped, and the input is filter, order and pagination.

| Item | Rule |
|---|---|
| admin search | `POST /v2/<entity>/search`, GQL `admin<X>s`. superadmin, no scope |
| scoped search | `POST /v2/<entity>/scoped/search`, GQL `scoped<X>s` (`my<X>s` for my). scope required (the scope section of BEP-1086) |
| offset arguments | The arguments are spread out: `admin<X>s(filter: Admin<X>Filter, orderBy: [<X>OrderBy!], limit: Int, offset: Int): <X>Page!`. With no arguments it is limit 10, offset 0 |
| Order | `<X>OrderBy` is one per entity and is `@oneOf`. The requested order applies and a nullable order column puts NULL last |
| Response and total count | GQL `<X>Page { items, totalCount }`, REST `{ items, total_count }`. The total count is read in the same SQL statement as the page. GQL does not count when `totalCount` is not selected and does not read rows when `items` is not selected. REST always counts |
| Filter types | `<X>Filter` holds only the entity's own fields (the common `state` and `desiredState` included) and is reused by the `filter` argument of a nested list and by `<Y>RelationFilter`. The top-level `Admin<X>Filter` (superadmin) and `Scoped<X>Filter` (scoped search) add only `AND`, `OR`, `NOT` (upper case) and relation filters to the fields of `<X>Filter`. REST refers to `<X>Filter` with `allOf`, GQL spreads the fields out (not wrapped in `own`), and `apischema check` checks that the fields match and that no other field is present. A filter on an enum field takes `<Enum>EnumFilter` (`equals`, `in`, `notEquals`, `notIn`), not a list of values, and `check` rejects a list of an enum |
| soft delete | A list selects by `state` of the filter. With no `state` condition in the filter or a nested filter, only the rows with `state` `ready` are returned. get returns a soft deleted row as well |

cursor search is provided as an operation separate from offset search only for the entities that need it, an entity that provides cursor also provides offset, and one field never mixes the arguments of the two modes. cursor search is implemented for the transition history and not yet for entity search.

| Layer | offset (default, every entity) | cursor (only entities that need it) |
|---|---|---|
| REST | `POST /v2/<entity>/search`, `.../scoped/search` | `POST /v2/<entity>/search/cursor`, `.../scoped/search/cursor` |
| GQL field | `admin<X>s`, `scoped<X>s` | `admin<X>Connection`, `scoped<X>Connection` |
| Arguments | `limit`, `offset` | `first`, `after` in GQL, `limit`, `after` in REST |
| Response | `<X>Page { items, totalCount }` | `<X>Connection { edges { node, cursor }, pageInfo }`. No total count field. In GQL, selecting only `pageInfo` reads only the order columns of limit+1 rows |
| `pageInfo` | None | The four fields of the Relay Cursor Connections spec: `hasNextPage`, `hasPreviousPage`, `startCursor`, `endCursor` |
| Order and cursor | The requested `orderBy` | Fixed to `created_at DESC, id DESC`, and `orderBy`, `last` and `before` are not accepted. A `(created_at, id)` index is needed. The cursor is base64url JSON `{v, t, id}` (version, order time of the last row, id). The filter and the scope must not change between pages, and the server may reject a cursor of a different condition. No filter hash is put in |
| Operation interface, store | `GlobalSearch`, `ScopedSearch` | `GlobalCursorSearch`, `ScopedCursorSearch` |

### Deletion lifecycle request and response

![Deletion lifecycle request and response](lifecycle-api.svg)

soft delete and restore change `state` in the api inside the request and answer the entity. purge writes `purged` to `desired_state` in the api and answers 202, and the worker transitions `state` to `purging` and does the cleanup and the row deletion (BEP-1087). The rule is the same for domain, project, user, vfolder and image.

| Operation | Response |
|---|---|
| soft delete, restore, update | Entity (the target Node in GQL) |
| purge | Accepts only an entity whose `state` is `deleted`, 202 and the entity. Otherwise 409 |
| update, delete, restore on an entity whose `desired_state` is `purged` | 409. Sending purge again returns the same entity |
| Progress, completion and failure | `state` `purging` means cleanup in progress, and it is done when `node` returns nothing. A failure keeps `purging` and retries, and the reason comes from the history query |
| force purge | Only for vfolder, image, session and deployment. The permission is the same as purge |
| session, deployment | A terminate request instead of the deletion lifecycle. The api changes only `desired_state` and answers 202 (BEP-1087) |
| `state` of the owner is not `ready` | Creation, restore and ownership transfer of a child are rejected with 409 |

| Rule for splitting operations | Rule |
|---|---|
| update | A simple reversible value change. Replica count. A disable that pauses a relation without cutting it is not an update but the soft delete of the relation |
| Separate operation | Deletion lifecycle, termination, a change with a different permission or a precondition |
| Request of a state | `desired_state` is not an input. session has stop, start and terminate, deployment has activate revision and terminate, resources have delete, restore and purge |
| Display of a state | `desiredState` and `state` are returned as they are, with no value that mixes the two |
| Transition history | One top-level query. Both offset and cursor are provided, and cursor is recommended. Use offset when `totalCount` is needed, but it can be slow with many rows. Transition history (`desired_state`, `state`) and observation history (`observed_state`) are merged in `created_at`, `id` order. Full time order, `category` and per-target queries are filters, not fields under entity types |
| Names | A single-row operation takes the id as an argument. A UUID is `entityId`, a Relay global ID is `id` |

### Requested fields and nested filters

![Requested field read and nested filter](read-shape.svg)

As BEP-1082 says, GQL reads only the columns of the selected top-level fields and REST reads every field, and reading an unselected field returns an error. A to-many nested filter uses `some`, `every`, `none` and `exists` of BEP-1060, and a matching mode without a condition is rejected with 400. The nested filter type (`<Y>RelationFilter`) and the nested rules of scoped search are not implemented (`Gate.Scope` passes only superadmin and a monitor on READ, and `search.Exists` is one level).

| Item | Rule |
|---|---|
| Read fields | The id always, the others as selected |
| DataLoader | A batch read reads every field and returns the gate result per id. Each Node type has one id loader, and a single-reference field reuses the loader of the target type. A list field under a parent uses a loader keyed by the parent id and the arguments, and a top-level search has no loader. `node` and `nodes` use a per-request loader |
| Filter name | The plural to-many relation name (`replicas`, `aliases`) |
| Filter type | One `<Y>RelationFilter { some, every, none, exists }` per target entity `<Y>`. `some`, `every` and `none` are `<Y>Filter`. nested is one level |
| `every` | A parent with no children is true as well. Existence is `exists` |
| soft delete | No default exclusion. A nested list also selects by `state` of the filter |

| Nested filter and order of scoped search | Rule |
|---|---|
| Permission | The READ permission of the nested target entity type is checked in every specified scope |
| scope condition | The search frame adds a "row inside that scope" condition outside the user's condition |
| Rows that belong to a parent | keypair, replica, label and the like use the parent's permission and are provided without sensitive columns |
| Target outside the scope | A relation to such a target is not provided, and an id filter such as `domainId` is used |
| `none`, `every` | Mean "inside this scope" |
| Adding | Relations are added one at a time |
