---
name: store-artifact-storage
type: constraints
description: "Partial unique index of the default mark"
scope: internal/store/api/artifactstorage
keywords: [artifactstorage, is_default]
sources:
  - internal/store/api/artifactstorage/specs.go
  - internal/store/api/artifactstorage/queries.sql
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
status: draft
---

# artifact storage store

The default mark of artifact storages. Background across packages is in the [store layout](../../KNOWLEDGE.md).

## The default mark is on one storage

- The mark column that limits a default to one (`artifact_storages.is_default`) is guarded by a partial unique index. A create or an update that sets the mark first clears the former mark in the same transaction, and the index rejects the one that sets the mark at the same time in another transaction as a conflict.
