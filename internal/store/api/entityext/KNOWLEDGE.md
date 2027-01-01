---
name: store-entity-extension
type: reference
description: "Permission of the enable and disable of an entity extension"
scope: internal/store/api/entityext
keywords: [entityext, SuperadminRequirement]
sources:
  - internal/store/api/entityext/store.go
  - internal/domain/entityext/operations.go
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
status: draft
---

# entity extension store

The write of the enabled states of entity extensions. Background across packages is in the [store layout](../../KNOWLEDGE.md).

## Entity extensions are enabled by a superadmin

- The enable and the disable of an entity extension are a `pipeline.Write` with `rbac.SuperadminRequirement`: `entity_extension` is not a permission type, so no role holds a bit on it. The list of the disabled ones is a global operation that a monitor passes too (`internal/domain/entityext/operations.go`).
