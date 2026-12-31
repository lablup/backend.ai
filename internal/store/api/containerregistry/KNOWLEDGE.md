---
name: store-container-registry
type: constraints
description: "Purge request and search checks of namespaces, no soft delete and order index of servers"
scope: internal/store/api/containerregistry
keywords: [containerregistry, containerregistrynamespace, purging, order index]
sources:
  - internal/store/api/containerregistry/rows.go
  - internal/store/api/containerregistry/specs.go
  - internal/store/api/containerregistry/ops.go
  - internal/store/api/containerregistry/store.go
  - internal/store/api/containerregistrynamespace/search.go
  - internal/store/api/containerregistrynamespace/projects.go
  - internal/store/api/containerregistrynamespace/queries.sql
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
status: draft
---

# container registry store

The stores of a container registry server and its namespaces. Background across packages is in the [store layout](../../KNOWLEDGE.md).

## A server and its namespaces have their own checks

- A test that puts a namespace in `purging` also sets `desired_state = 'purged'`: `ck_container_registry_namespaces_purge_request` rejects a `purging` row without it.
- A scoped search checks the permission first and then that every namespace of the request exists (not found otherwise), so a rejected request does not tell whether a namespace exists.
- An entity with no soft delete (the container registry server) implements `Rows`, `Edit` and `Searchable` and not `Lifetime`. Its purge request has no `standard` function, so the store does not provide it yet.
- `searchtest.CheckOrderIndexes` checks the order fields of an entity store; the order by `url` of the container registry server is served by `container_registries(url, id)`.
