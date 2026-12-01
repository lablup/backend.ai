<!-- context-for-ai
type: detail-doc
parent: BEP-1087 (v2 Worker)
scope: Deletion lifecycle reconcile
depends-on: [execution.md]
-->

# BEP-1087: Deletion lifecycle reconcile

## Design

### terminating, deleted, purge

![Deletion lifecycle reconcile](deletion.svg)

BEP-1084 decides the deletion request and the state values, and this document covers only the reconcile of the worker. It moves an entity whose restore grace period has ended to `terminating`, terminates the external resources through their own termination paths, and moves to `deleted` only after confirming completion by a report. After the retention period it purges in batches starting from the child tables (BEP-1069, BEP-1063).

| Step | What the worker does |
|---|---|
| `terminating` | A termination request per external resource, such as the kernels of a session, the files of a vfolder, the routes of a deployment endpoint |
| `deleted` | Moves after every external resource is terminated |
| purge | Deletes in batches from the child tables after the retention period |
| Failure | Retry. Orphan cleanup is a safety net. The only exit is force purge, recorded in the audit log |

Rejected: synchronous deletion inside the request. External resources do not fit in one transaction, so the row would disappear first.
