---
name: v2-volume-usage-job-decisions
type: decision-table
description: "Periodic job of the worker that stores the usage of the quota scopes of storage volumes"
scope: internal/worker/volumeusage
keywords: [volume usage, quota scope, Storage Proxy, lease]
sources:
  - internal/worker/volumeusage
  - internal/store/worker/volumeusage
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
status: stable
---

# Volume usage job of the worker

The worker stores the usage of the quota scopes of the volumes a Storage Proxy serves.

## The worker has the usage computed and stores it

| Decision | Where it is fixed |
|---|---|
| With a Storage Proxy configured, the worker has the usage of the quota scopes of its volumes computed and stores it. Under the lease of the vfolder it requests one computation per volume every `-volume-usage-interval` (default 5m), reads the file the Storage Proxy signs and writes only the changed values to `storage_volume_quota_scope_usages`. The computation time is `storage_volumes.usage_computed_at`. When several volume rows have one name, the ready row of the smallest id holds the usage. A computation to be requested again keeps its operation id (a `superseded` one takes a new id), and a result computed more than 1 minute ahead of the current time is not stored | `internal/worker/volumeusage`, `internal/store/worker/volumeusage` |
