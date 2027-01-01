---
name: store-session-template
type: constraints
description: "Immediate purge of a soft deleted session template and the update of a deleted one"
scope: internal/store/api/sessiontemplate
keywords: [sessiontemplate, PurgeNow, lifecycle.Conflicts]
sources:
  - internal/store/api/sessiontemplate/ops.go
  - internal/store/api/sessiontemplate/rows.go
  - internal/store/api/sessiontemplate/specs.go
  - internal/store/api/sessiontemplate/store.go
  - internal/store/api/sessiontemplate/queries.sql
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
status: draft
---

# session template store

The purge and update of a session template. Background across packages is in the [store layout](../../KNOWLEDGE.md).

## A session template has no desired state

- A session template (`store/api/sessiontemplate`) has no desired state, so its purge deletes the row at once (`standard.PurgeNow`) and only a soft deleted template is purged. Its kernel groups, environment, resource slots and mounts are rows of child tables that an update replaces as a whole.
- An update of a deleted session template is answered with the conflict of `lifecycle.Conflicts.Update`, `the session template is deleted`.
