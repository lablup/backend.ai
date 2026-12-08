<!-- context-for-ai
type: detail-doc
parent: BEP-1086 (v2 API)
scope: bulk update, soft delete, restore and purge with a scope, and relation operations (link, unlink, enable and disable, bulk included)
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

As BEP-1075 says, a relation that joins two entities is identified only by the UUIDs of both ends and the row id is not exposed in the API. The operations are named link, unlink, enable and disable, bulk takes the `partialBulk` prefix, and the permission is required on both ends: link is CREATE, and unlink, enable and disable are SOFT_DELETE. An operation that leaves the relation returns the relation Node, and unlink returns `purgedId` and the UUIDs of both ends.

| Operation | Rule |
|---|---|
| link | Inserts a new row only. An already joined pair is a conflict (409, `<entity>_create_conflict`) for a single request and for partialBulk |
| unlink | Same as purge. Deletes the row and both reads. A pair that is not joined is not found |
| disable, enable | Exist only for a relation that has `deleted_at`. disable is the soft delete of the relation and writes only `deleted_at`, keeping both reads. enable is the restore of the relation |
| Value change | When the relation has a value, `update<Relation>` requires UPDATE on both ends. Only the rule exists and there is no implementation. A business verb (assign, revoke) is not used |
| Read | The relation type is a Node. Its id is a composite key of both end UUIDs (base64 of `<type>:<first uuid>:<second uuid>`). `node(id:)` returns it only when READ on both ends exists and the pair is joined, otherwise null |
| bulk | `POST /v2/<relation>/partial-bulk-link`, `.../partial-bulk-unlink`, GQL `partialBulkLink<Relation>`, `partialBulkUnlink<Relation>`. The bulk of enable and disable follows the same naming (`partialBulkEnable<Relation>`, `partialBulkDisable<Relation>`). `items` is a pair of both end UUIDs |
| gate, input and response of bulk | Decides the permission on both end scopes per pair, and a denied pair goes into `failed`. The item count, the empty list and the duplicate pair are the same as partial bulk. `successes` (the relation Node for link, `purgedId` and both end UUIDs for unlink), `failed` (both end UUIDs and message) |
