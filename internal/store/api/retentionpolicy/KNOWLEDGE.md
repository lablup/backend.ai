---
name: store-retention-policy
type: reference
description: "Retention period as an interval of whole days"
scope: internal/store/api/retentionpolicy
keywords: [retention_policies, make_interval]
sources:
  - internal/store/api/retentionpolicy/queries.sql
  - internal/store/api/retentionpolicy/specs.go
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
status: draft
---

# retention policy store

The stored form of a retention period. Background across packages is in the [store layout](../../KNOWLEDGE.md).

## A retention period is whole days

- `retention_policies.retention_period` is an interval written in whole days by `make_interval(days => ...)`; the store reads it back as days from the months, days and microseconds of the interval.
