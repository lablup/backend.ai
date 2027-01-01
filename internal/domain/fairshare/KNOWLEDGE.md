---
name: v2-fair-share-decisions
type: decision-table
description: "Decisions of fair share and usage bucket: scoped search of targets, field rows without a resource group FK, order indexes, aggregate over a child table, worker observation and calculation routines"
scope: internal/domain/fairshare
keywords: [fair share, usage bucket, GROUPING SETS, fair-share-observe, fair-share-calculate]
sources:
  - internal/store/api/fairshare/domain.go
  - internal/store/api/fairshare/project.go
  - internal/store/api/fairshare/user.go
  - internal/store/api/fairshare/queries.sql
  - internal/store/api/usagebucket/bulk.go
  - internal/store/api/usagebucket/search.go
  - internal/store/api/usagebucket/aggregate.go
  - internal/store/api/usagebucket/store.go
  - internal/domain/fairshare
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
updated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
status: stable
---

# Fair share and usage bucket decisions

Fair share weighs targets by the resources they used, and usage buckets hold that usage. These are the decisions of their search, order, aggregate and worker routines.

## Fair share and usage bucket

| Decision | Where it is fixed |
|---|---|
| The scoped search of a fair share lists every target (domains in `ready`, projects that are not deleted, user and project member pairs) joined with the stored rows of the resource group. The search frame cannot join from the target table, so filter, order and page run in Go (`fairshare.Select*`). The cross join reads every target before the page is cut, so the cost grows with the targets. The member pairs come from `entity_memberships`, `virtual_entities` and `scope_bindings` | `internal/domain/fairshare/select.go` |
| A usage bucket field row has no FK to its resource group. Rows of a purged resource group are readable only through the global READ, and the gate of the bulk and node reads is the owner resource group | `internal/store/api/usagebucket` |
| The order by `period_start` of a usage bucket is served by `(period_start, id)` on each of the three tables, and the usage bucket test checks the whole order map with `searchtest.CheckOrderIndexes` | `internal/store/api/usagebucket/store_test.go` |
| The aggregate of the search frame measures a column of the Spec table only. The usage bucket aggregate, which measures a child table (the usage in the slot table), builds its own `GROUPING SETS` statement | `internal/store/api/usagebucket/aggregate.go`, `internal/store/api/search/aggregate.go` |
| The worker registers the observation and the calculation as routines under the leases `fair-share-observe` (1m) and `fair-share-calculate` (5m); `-fair-share-observe-interval` and `-fair-share-calculate-interval` set the periods. The calculation writes `scheduling_rank` and the factors, which the fair share reads of the API serve. The session scheduling of the worker does not read them, so turning the routines on changes no scheduling order | `internal/worker/app/jobs.go`, `internal/worker/machines/fairshare` |
| BEP-1026 observes at the batch scheduler trigger. The routine observes every 1m, which keeps the delay inside one slice, and records the gap of a kernel that was never observed up to the lookback of its profile, a day of slices per pass | `internal/domain/fairshare/observe.go`, `internal/worker/machines/fairshare` |
| A replica that runs without a session is recorded by the same plan as a kernel and charged to the owner of its deployment, the user of a replica session. A replica that runs as a session is recorded by its kernels, so it is counted once | `internal/domain/fairshare/observe.go`, `internal/store/worker/fairshare` |
