<!-- context-for-ai
type: detail-doc
parent: BEP-1086 (v2 API)
scope: bulk update, soft delete, restore and purge with a scope, and relation operations (bulk link and unlink included)
depends-on: [bulk.md]
-->

# BEP-1086: Scoped writes and relations

## Design

### bulk writes with a scope

![bulk write with a scope](scoped-write.svg)

A single-entity write is targeted by id, but a bulk write can be narrowed to the items in a scope. A request takes `scope` and `ids` or `items`, decides the gate per scope, then checks that each item is in the scope and checks the item permission. The item count and the response are the same as partial bulk, and an item outside the scope goes into `failed`.

| Operation | REST |
|---|---|
| scoped update | `POST /v2/<entity>/scoped/partial-bulk-update` |
| scoped soft delete | `POST /v2/<entity>/scoped/partial-bulk-delete` |
| scoped restore | `POST /v2/<entity>/scoped/partial-bulk-restore` |
| scoped purge | `POST /v2/<entity>/scoped/partial-bulk-purge` |
| scope input | Same as the scope input of search. An empty list is rejected |
| GQL | `scoped` prefix |
| Schema | The scoped write paths and GQL fields are not in the schema, so this BEP adds them the same way as aggregate |

### Relation operations

![Relation operations and end scopes](relation-ops.svg)

As BEP-1075 says, a relation that joins two entities is identified only by the UUIDs of both ends and the row id is not exposed in the API. link and unlink require the permission on both end scopes, and soft delete and restore exist only for a relation that has `deleted_at` and use the same permission as unlink. An operation that leaves the relation returns the relation Node, and unlink returns `purgedId` and the UUIDs of both ends.

| Operation | Rule |
|---|---|
| link | Inserts a new row only. An already joined pair is a domain error |
| unlink | Same as purge. Deletes the row and both reads |
| soft delete, restore | Writes only `deleted_at`. Both reads are kept |
| Read | The relation type is a Node. `node(id:)` requires read on both end scopes |
| bulk link, unlink | `POST /v2/<relation>/partial-bulk-link`, `.../partial-bulk-unlink`, GQL `partialBulkLink<Relation>`, `partialBulkUnlink<Relation>`. `items` is a pair of both end UUIDs |
| gate and input of bulk | Decides the permission on both end scopes per pair, and a denied pair goes into `failed`. The item count, the empty list and the duplicate pair are the same as partial bulk |
| Response of bulk | `successes` (the relation Node for link, `purgedId` and both end UUIDs for unlink), `failed` (both end UUIDs and message) |
