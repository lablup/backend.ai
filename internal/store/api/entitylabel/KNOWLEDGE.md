---
name: store-entity-label
type: constraints
description: "Owner of a label write read before the gate"
scope: internal/store/api/entitylabel
keywords: [entitylabel, label owner]
sources:
  - internal/store/api/entitylabel/queries.sql
  - internal/store/api/entitylabel/write.go
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
status: draft
---

# entity label store

The write of a label. Background across packages is in the [store layout](../../KNOWLEDGE.md).

## A label write names its owner

- A write on a label names its owner, so the store reads the owner of the label from the primary before the gate decides, and the body checks the row again.
