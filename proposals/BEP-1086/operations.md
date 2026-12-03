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

A single-entity operation targets an entity by id, so it takes no scope. An update input leaves omitted fields unchanged and clears a field sent as `null`. Operations that differ only in permission stay one operation, and an `admin_` operation is split only when admin writes more fields.

| Operation | REST | Response |
|---|---|---|
| create | `POST /v2/<entity>` | Entity |
| get | `GET /v2/<entity>/{id}` | Entity |
| update | `PATCH /v2/<entity>/{id}` | Entity |
| soft delete | `POST /v2/<entity>/{id}/delete` | Entity |
| restore | `POST /v2/<entity>/{id}/restore` | Entity |
| purge | `POST /v2/<entity>/purge` | The deletion lifecycle table below |

### search

![Two kinds of search and pagination](search.svg)

search is of two kinds, admin and scoped, and the input is filter, order and pagination.

| Item | Rule |
|---|---|
| admin search | `POST /v2/<entity>/search`, GQL `admin<X>s`. superadmin, no scope |
| scoped search | `POST /v2/<entity>/scoped/search`, GQL `scoped<X>s` (`my<X>s` for my). scope required (the scope section of BEP-1086) |
| offset arguments | The arguments are spread out: `admin<X>s(filter: Admin<X>Filter, orderBy: [<X>OrderBy!], limit: Int, offset: Int): <X>Page!`. With no arguments it is limit 10, offset 0 |
| Order | `<X>OrderBy` is one per entity and is `@oneOf`. The requested order applies and a nullable order column puts NULL last |
| Response and total count | GQL `<X>Page { nodes, totalCount }`, REST `{ nodes, total_count }`. The total count is read in the same SQL statement as the page. GQL does not count when `totalCount` is not selected and does not read rows when `nodes` is not selected. REST always counts |
| Filter types | The top level is `Admin<X>Filter` (superadmin) and `Scoped<X>Filter` (scoped search). `AND`, `OR` and `NOT` (upper case) sit only at the top level. `<X>Filter` holds only the entity's own fields, spread out and not wrapped in `own`, and is reused by nested and relation fields |
| soft delete | A soft deleted row is left out of the list by default and is included by the deletion condition of the filter. get returns a soft deleted row as well |

cursor search is provided as an operation separate from offset search only for the entities that need it, an entity that provides cursor also provides offset, and one field never mixes the arguments of the two modes. cursor search is not implemented.

| Layer | offset (default, every entity) | cursor (only entities that need it) |
|---|---|---|
| REST | `POST /v2/<entity>/search`, `.../scoped/search` | `POST /v2/<entity>/search/cursor`, `.../scoped/search/cursor` |
| GQL field | `admin<X>s`, `scoped<X>s` | `admin<X>Connection`, `scoped<X>Connection` |
| Arguments | `limit`, `offset` | `first`, `after` in GQL, `limit`, `after` in REST |
| Response | `<X>Page { nodes, totalCount }` | `<X>Connection { edges { node, cursor }, pageInfo }`. No total count field |
| `pageInfo` | None | The four fields of the Relay Cursor Connections spec: `hasNextPage`, `hasPreviousPage`, `startCursor`, `endCursor` |
| Order and cursor | The requested `orderBy` | Fixed to `created_at DESC, id DESC`, and `orderBy`, `last` and `before` are not accepted. A `(created_at, id)` index is needed. The cursor is base64url JSON `{v, t, id}` (version, order time of the last row, id). The filter and the scope must not change between pages, and the server may reject a cursor of a different condition. No filter hash is put in |
| Operation interface, store | `AdminSearch`, `ScopedSearch` | `AdminCursorSearch`, `ScopedCursorSearch` |

### Deletion lifecycle request and response

![Deletion lifecycle request and response](lifecycle-api.svg)

As BEP-1084 says, api records a deletion request only as a lifecycle intent and the worker advances the state (BEP-1087). So the Go response carries the lifecycle intent and the lifecycle state instead of the `purge_status` of BEP-1069, and the wait for completion of the existing API is gone. purge of an entity without a lifecycle intent finishes inside the request.

| Operation | Response |
|---|---|
| soft delete, restore, update | Entity (the target Node in GQL) |
| purge that took an intent | 202 and the entity. No `purgedId` |
| purge that finished inside the request | 200 and the UUID. GQL has `purgedId` and `entityId` |
| force purge | Does not wait. The permission is the same as purge and the response is the same as the purge that finished inside the request above |
| update, delete, restore on a purge in progress | 409. Sending purge again returns the same entity |
| Completion and failure | Done when `node` returns nothing. A failure is the failed state of the same entity |
| GQL payload | A separate `Purge<X>Payload`, and the `Delete*` payload has no `purgedId` |

### Requested fields and nested filters

![Requested field read and nested filter](read-shape.svg)

As BEP-1082 says, GQL reads only the columns of the selected top-level fields and REST reads every field, and reading an unselected field returns an error. A to-many nested filter uses `some`, `every`, `none` and `exists` of BEP-1060, and a matching mode without a condition is rejected with 400. The nested filter type (`<X>RelationFilter`) and the nested rules of scoped search are not implemented (`Gate.Scope` passes only superadmin and `search.Exists` is one level).

| Item | Rule |
|---|---|
| Read fields | The id always, the others as selected |
| DataLoader | A batch read reads every field and returns the gate result per id |
| Filter name | The plural to-many relation name (`replicas`, `aliases`) |
| Filter type | One `<X>RelationFilter { some, every, none, exists }` per target entity. nested is one level |
| `every` | A parent with no children is true as well. Existence is `exists` |
| soft delete | The default exclusion of rows applies only to the top-level search |

| Nested filter and order of scoped search | Rule |
|---|---|
| Permission | The READ permission of the nested target entity type is checked in every specified scope |
| scope condition | The search frame adds a "row inside that scope" condition outside the user's condition |
| Rows that belong to a parent | keypair, replica, label and the like use the parent's permission and are provided without sensitive columns |
| Target outside the scope | A relation to such a target is not provided, and an id filter such as `domainId` is used |
| `none`, `every` | Mean "inside this scope" |
| Adding | Relations are added one at a time |
