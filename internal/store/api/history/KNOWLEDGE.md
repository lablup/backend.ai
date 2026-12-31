---
name: store-history
type: design-rationale
description: "Merge of transition history and runtime observations, offset and cursor pages"
scope: internal/store/api/history
keywords: [history, runtime_observations, transition_history, observed_state, MaxOffset]
sources:
  - internal/store/api/history/search.go
  - internal/store/api/history/observation.go
  - internal/store/api/history/queries.sql
  - internal/store/api/history/store.go
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
updated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
status: draft
---

# history search store

The history search of the API server. Background across packages is in the [store layout](../../KNOWLEDGE.md).

## The history search reads two tables

- The history search of the API server (`store/api/history`) reads `runtime_observations` as well as `transition_history` and merges the two newest first. An observation is a record of the category `observed_state`: `to_state` is its state, `from_state` the state of the previous observation of the same external object, and it has no actor. A condition on the actor or `from_state` excludes the observations. An offset page reads both tables down to the end of the page, so `Options.MaxOffset` bounds the offset. A category condition that selects one table reads that table only. A cursor page orders the items of both tables by `(created_at, id)`, newest first.
