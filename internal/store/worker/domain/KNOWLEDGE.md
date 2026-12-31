---
name: worker-store-domain
type: constraints
description: "Tables the domain purge query does not name"
scope: internal/store/worker/domain
keywords: [worker domain, purge, networks]
sources:
  - internal/store/worker/domain
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
status: draft
---

# domain worker store

The worker store of the domain purge. Background across packages is in the [store layout](../../KNOWLEDGE.md).

## The domain purge reads projects

- A table that reaches the worker store through a foreign key of another table is not named by the domain purge query. The `networks` table belongs to a project, so the domain purge reads its projects only.
