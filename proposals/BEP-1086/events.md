<!-- context-for-ai
type: detail-doc
parent: BEP-1086 (v2 API)
scope: Recording and delivery of event rows, GQL subscription
depends-on: []
-->

# BEP-1086: Events and subscription

## Design

### Event recording and delivery

![Event recording and delivery](event-flow.svg)

The writer of a value (api, worker, reporter) records the change, history and event row in one transaction and announces the id with NOTIFY. An api replica receives the id with LISTEN, reads the content from the DB and delivers it to the subscribed clients. Event rows are kept briefly for delivery and are deleted together on purge (BEP-1084).

| Item | Rule |
|---|---|
| Recording | In the same transaction as history. A change that is not recorded is not delivered |
| NOTIFY | Carries the id only. The content comes from a DB read |
| Connection | A direct Postgres connection for LISTEN, with a per-server connection limit |
| Not used | MQ, Valkey, etcd, SSE |
| Difference from Python | The LISTEN of an api replica replaces the delivery of the event hub |

### GQL subscription

![subscription names and errors](subscription.svg)

Client events are delivered through GQL subscription and SSE is not provided. Names and payloads follow the 6 in `v2-schema.graphql`, and an error during a stream is converted to the same `extensions.code` as a query. A WebSocket connection request goes through the same auth frame as other requests.

| Item | Rule |
|---|---|
| Transport | The `graphql-transport-ws` protocol |
| Names | `artifactStatusChanged`, `artifactImportProgressUpdated`, `deploymentStatusChanged`, `replicaStatusChanged`, `schedulingEventsBySession`, `backgroundTaskEvents` |
| End | `backgroundTaskEvents` sends the completed, cancelled and failed events and ends |
| Errors | Error codes are the same as a query and 5xx shows only the title |
