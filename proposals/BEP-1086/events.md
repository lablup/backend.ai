<!-- context-for-ai
type: detail-doc
parent: BEP-1086 (v2 API)
scope: Shape of the entity change subscription, reads and delivery, SSE
depends-on: []
-->

# BEP-1086: Events and subscription

## Design

### Change reads and delivery

![Change reads and delivery](event-flow.svg)

Once per second, an api replica reads the state columns of the subscribed ids from the primary with one query per entity kind and sends only the changed ids to the client. Without a subscription it does not read. There is no event row and no LISTEN in the api.

| Item | Rule |
|---|---|
| Source | `desired_state` and `state` of the entity row. An update that is not a transition is not sent |
| Start order | Registers the subscription, then reads and sends the current values first |
| Read failure | Read again in the next period |
| Slow client | Keeps only the latest value per id, and closes the connection if it still falls behind |
| Short transitions | A state that passes within one period is not sent. All transitions come from the history query |
| Not used | MQ, Valkey, etcd, event rows |

Rejected: NOTIFY on every transition. NOTIFY inside a write transaction lowers the throughput of 64 concurrent writes from 20,865 tps to 1,206 tps (PostgreSQL 16.3).

### GQL subscription

![subscription names and errors](subscription.svg)

Each entity has one subscription `<x>Changed(ids)`, delivered by SSE. An error during a stream is converted to the same `extensions.code` as a query.

| Item | Rule |
|---|---|
| Transport | SSE. A subscription request goes through the same auth middleware as other POST requests |
| Input | At most 100 `ids` |
| Permission | Checked by the gate at the start and on every value sent. The connection closes when the login session is revoked |
| End | An id whose row is deleted is announced in a last event, and the subscription ends when every id has ended |
| Server shutdown | Subscription connections close first so the client reconnects to another replica |
| Legacy names | `artifactStatusChanged`, `deploymentStatusChanged`, `replicaStatusChanged` and `schedulingEventsBySession` are replaced by `<x>Changed` |
| Follow-ups | Changes of a list, progress (`artifactImportProgressUpdated`, `backgroundTaskEvents`) |
