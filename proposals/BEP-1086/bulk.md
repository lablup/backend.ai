<!-- context-for-ai
type: detail-doc
parent: BEP-1086 (v2 API)
scope: Request, gate and response of partial bulk update, soft delete, restore and purge
depends-on: [operations.md]
-->

# BEP-1086: partial bulk

## Design

### Request and response

![partial bulk request and response](partial-bulk.svg)

partial bulk is a write that answers per item, and it exists for update, soft delete, restore and purge. A request takes at least one of `ids` or `items`, and the response returns the processed entities together with the failed items. An item failure goes into `failed` and is not an error response.

| Operation | REST | Input |
|---|---|---|
| update | `POST /v2/<entity>/partial-bulk-update` | `items`: id and update input |
| soft delete | `POST /v2/<entity>/partial-bulk-delete` | `ids` |
| restore | `POST /v2/<entity>/partial-bulk-restore` | `ids` |
| purge | `POST /v2/<entity>/partial-bulk-purge` | `ids` |
| GQL | `partialBulk<Operation><Entity>`, `admin` prefix if admin only | Same input as REST |
| Response | `successes` (processed entities), `failed` (id and message) | |

### gate and transaction

![atomic and partial](bulk-kinds.svg)

The gate decides per entity, and denied items go into `failed` while the rest proceed. There is a savepoint per item, so the failure of one item does not roll back the writes of the others. A write without a failure channel is atomic and uses `AtomicBulk` in the name.

| Kind | Rule |
|---|---|
| partial | Has a `failed` channel. `PartialBulk` in the name |
| atomic | No `failed` channel. `AtomicBulk` in the name, and if any item fails everything is rolled back |
| Name | After the access prefix. The rest is the single-entity name as is, no plural |
