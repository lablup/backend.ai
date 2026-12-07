<!-- context-for-ai
type: detail-doc
parent: BEP-1086 (v2 API)
scope: Polling of the entity state change, read location, polling period
depends-on: []
-->

# BEP-1086: State change reads

## Design

### State change reads

v2 has no GQL subscription and no SSE. A screen receives state changes by a client that polls the existing queries (`nodes(ids)`, bulk get, search). A screen that needs only the state selects only the state fields (`desired_state`, `state`), and there is no operation only for the state; the server keeps no subscription state, no event row and no LISTEN in the api.

| Item | Rule |
|---|---|
| Polling period (client recommendation) | 1 to 2 seconds during a transition (`desired_state` is set or `state` is in transition), 30 seconds when stable, and stopped while the tab is hidden |
| Read location | Standby. Compares both the user LSN and the permission LSN (`ReadStandby`, BEP-1094) |
| Permission | Checked by the same gate as an ordinary query, on every request |
| Reason for the read location | When the standby has not replayed a request just made, the screen would show the value from before the request |
| Short transitions | A state that passes within one period is not received. All transitions come from the history query |
| Legacy replacement | `artifactStatusChanged`, `artifactImportProgressUpdated`, `replicaStatusChanged`, `schedulingEventsBySession`, `backgroundTaskEvents`, `deploymentStatusChanged` and the SSE of the background task progress are replaced by polling |
| Not used | MQ, Valkey, etcd, event rows |

### Rejected alternatives

| Alternative | Reason |
|---|---|
| Server polling subscription | The server reads the standby every second, groups the subscribed ids and sends only the changed ids as change events. The reflection time is close to client polling, and it costs more to implement: SSE connection management, memory to compare changes, a maximum lifetime, a limit per user and reconnect handling. Review again when many clients watch the same item or a reflection within 1 second is needed |
| NOTIFY on every transition | NOTIFY inside a write transaction lowers the throughput of 64 concurrent writes from 20,865 tps to 1,206 tps (PostgreSQL 16.3). The commit of the transaction that sent NOTIFY is serialized by a database-wide lock. A standby cannot LISTEN, and a notification sent while the connection is down is lost |
| Reading the WAL (logical decoding) | Requires operating a replication slot and WAL retention on the primary |

Reference: the live query of Hasura polls every second, groups the subscriptions of the same query and runs it on a read replica.
