---
name: store-worker-storage-proxy
type: constraints
description: "Storage Proxy worker keys and request attempts"
scope: internal/store/worker/storageproxy
keywords: [storage_proxy_worker_keys, storage_proxy_attempts]
sources:
  - internal/store/worker/storageproxy
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
status: draft
---

# storage proxy worker store

The worker store of the Storage Proxy. Background across packages is in the [store layout](../../KNOWLEDGE.md).

## The keys and attempts of the Storage Proxy are the worker side

- The worker keys of the Storage Proxies (`storage_proxy_worker_keys`) are read by the worker store only. The key is stored in the encrypted form of `domain/secret` under a key encryption key that only the worker config holds (`-storage-proxy-key-encryption-file`), and the migration grants the table to no role: the operator grants `SELECT` and `INSERT` to the worker role, so the API server cannot read it. The Storage Proxy of a volume comes from the worker config (`-storage-proxies-file`); with none configured the vfolder Machine keeps the fake `StorageProxy`, and with one or more a volume none serves is an error. The attempt state of the requests (`storage_proxy_attempts`) is one row per operation on its runtime object (a foreign key with `ON DELETE CASCADE`, so the purge of the vfolder deletes it); the worker role needs `SELECT`, `INSERT` and `UPDATE` on it, the first write of an attempt (`StartAttempt`) wins only when the stored attempt is older, so of two writers only one writes the expiry, and an update of the attempt (`SaveAttempt`) never changes the expiry.
