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

search is of two kinds, admin and scoped, and the input is filter, order and pagination. pagination takes the offset mode only (`limit`, `offset`), and with no arguments it is limit 10, offset 0. A soft deleted row is left out of the list by default and is included by the deletion condition of the filter, and get returns a soft deleted row as well.

| Item | Rule |
|---|---|
| admin search | `POST /v2/<entity>/search`. superadmin, no scope |
| scoped search | `POST /v2/<entity>/scoped/search`. scope required (the scope section of BEP-1086) |
| offset | `limit`, `offset`. The requested order applies. A nullable order column puts NULL last |
| Result | `nodes`, `totalCount` |
| GQL | `admin`, `scoped` and `my` prefixes. The arguments `limit` and `offset` are accepted |

Names of offset and cursor search (cursor search is not implemented)

| Layer | offset (default, every entity) | cursor (only entities that need it) |
|---|---|---|
| REST | `POST /v2/<entity>/search`, `.../scoped/search` | `POST /v2/<entity>/search/cursor`, `.../scoped/search/cursor` |
| GQL field | `admin<X>s`, `scoped<X>s` | `admin<X>Connection`, `scoped<X>Connection` |
| Arguments | `limit`, `offset` | `first`, `after` in GQL, `limit`, `after` in REST |
| Response | `<X>Page { nodes, totalCount }` | `<X>Connection { edges { node, cursor }, pageInfo { hasNextPage, endCursor } }` (the Relay Cursor Connections spec) |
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

As BEP-1082 says, GQL reads only the columns of the selected top-level fields and REST reads every field. A to-many nested filter uses `some`, `every`, `none` and `exists` of BEP-1060, and a matching mode without a condition is rejected with 400. Reading an unselected field returns an error.

| Item | Rule |
|---|---|
| Read fields | The id always, the others as selected |
| DataLoader | A batch read reads every field and returns the gate result per id |
| Filter name | The plural to-many relation name (`replicas`, `aliases`) |
| `every` | A parent with no children is true as well. Existence is `exists` |
