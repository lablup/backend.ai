---
name: store-metric-chart
type: constraints
description: "Target without a foreign key and the lock order of the users row and the chart row"
scope: internal/store/api/metricchart
keywords: [metricchart, metric_charts, users row lock]
sources:
  - internal/store/api/metricchart/queries.sql
  - internal/store/api/metricchart/store.go
  - internal/store/api/metricchart/write.go
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
status: draft
---

# metric chart store

The locks of a metric chart write. Background across packages is in the [store layout](../../KNOWLEDGE.md).

## A chart write locks the user row first

- `metric_charts.target_id` has no foreign key: a chart stays when its target is purged. A create locks the `users` row `FOR NO KEY UPDATE` before it counts, so concurrent creates do not pass the limit per user. Every write of a chart locks the `users` row before the chart row (`FOR SHARE` except the create), the order of the purge of a user (`users`, then the cascade).
