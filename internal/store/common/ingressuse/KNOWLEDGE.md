---
name: store-ingress-use
type: constraints
description: "Allowed use of the default authenticated group written by a create of a domain or a project"
scope: internal/store/common/ingressuse
keywords: [ingressuse, default group, ingress gateway group]
sources:
  - internal/store/common/ingressuse
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
status: draft
---

# store ingressuse

The allowed use of the default ingress gateway group. Background across packages is in the [store layout](../../KNOWLEDGE.md).

## A create writes the allowed use of the default group

- A write that creates a domain, a project or a personal project writes the allowed use of the default authenticated group in the same transaction through `store/common/ingressuse`. It takes the lock of the default mark shared and reads the default group; a write that moves the mark takes the lock exclusive, so it waits for the creates that read the previous group. With no default authenticated group the create writes no relation.
