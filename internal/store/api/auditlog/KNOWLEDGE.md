---
name: store-audit-log
type: reference
description: "Standby read of the audit log and the scopes of a page"
scope: internal/store/api/auditlog
keywords: [auditlog, ReadStandbyPermissionOnly]
sources:
  - internal/store/api/auditlog
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
updated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
status: draft
---

# audit log store

The read of the audit log. Background across packages is in the [store layout](../../KNOWLEDGE.md).

## The audit log is read from the standby

- The audit log read declares `ReadStandbyPermissionOnly`, and the scopes of a page are read in one statement after the page.
- `Audit` of the `pipeline.Env` records the entry of a successful export; a search records none.
