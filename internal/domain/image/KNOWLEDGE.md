---
name: v2-image-decisions
type: decision-table
description: "Decisions of the image port: resource limit child table, reads under a namespace, alias ids and writes, label overrides, service ports, purge"
scope: internal/domain/image
keywords: [image, ImageAlias, image_resource_limits, labelOverrides, service-ports]
sources:
  - internal/domain/image
  - internal/store/api/image/search.go
  - internal/store/api/image/rows.go
  - internal/store/api/image/store.go
  - internal/store/api/image/specs.go
  - internal/store/api/image/alias.go
  - internal/store/api/image/queries.sql
  - internal/store/worker/image
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
updated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
status: stable
---

# Image decisions

An image is scanned from a registry namespace and has aliases and resource limits. These are the decisions of its port.

The writes of the images table are described in the [image store](../../store/api/image/KNOWLEDGE.md).

## Decided in the image port

| Decision | Where it is fixed |
|---|---|
| An image has a child table (`image_resource_limits`). The global search is `standard.GlobalSearch` with a `standard.Filler` that reads the limits of the page with one more statement. The scoped, public and under-namespace searches are `pipeline` read types that read the limits the same way | `internal/store/api/image/search.go`, `internal/store/api/image/rows.go`, `internal/store/api/image/store.go` (`fillLimits`) |
| The images under a namespace are `ReadScopeEach` with the namespace as the parent scope, and the aliases under an image are `ReadNested` on the READ of the image. A GraphQL field under a parent reads them through a loader keyed by the parent and the arguments (`listLoader`). The loaders of `Image.aliases` and `ContainerRegistryNamespace.images` are `imageAliases` and `namespaceImages` of `requestLoaders`. Those of `ArtifactStorage.namespaces` and `StorageBackend.storageVolumes` are `storageNamespaces` and `storageVolumes` | `internal/store/api/image/search.go`, `internal/api/graphql/resolver/image.go` |
| The Relay id of `ImageAlias` is the pair of the image uuid and the alias uuid (`EncodePairID`), and the `ImageAlias` loader reads the pairs with one alias list | `internal/api/graphql/resolver/image.go` |
| An update changes `type`, `label_overrides` and the resource limits. The scan-decided values (address, digest, `is_local`, `labels`) have no input. `accelerators` is recomputed on each update from the scanned label `ai.backend.accelerators` and the override of the same key, the override first, and a `null` override leaves none | `internal/domain/image/labels.go`, `internal/store/api/image/specs.go` |
| The label `ai.backend.service-ports` of `labelOverrides` is checked for its format, protocols, the range 1025 to 65534, the reserved ports 2000 to 2003, 2200 and 7681, and a port that two services share. `pty` is skipped | `internal/domain/image/labels.go` |
| An image whose purge is requested or under way takes no update and no alias add, and a restore needs a ready namespace. A purge request on an image a deployment revision preset refers to is a conflict too, since the restricting foreign key would keep it in purging. All of them are conflicts | `internal/domain/image/rules.go`, `internal/store/api/image/rows.go` |
| An alias add and remove are writes on the image entity type as a whole (UPDATE, superadmin), and the audit entry names the image | `internal/store/api/image/alias.go` |
| The worker purge deletes the row with its aliases, limits and graph node. It does not delete the tag in the registry (UntagImage is a follow-up), and the purge of the namespace (`owner_purge`) is not handled in this Machine | `internal/store/worker/image/image.go`, `internal/worker/machines/image` |
| `Image.namespace`, `Image.installedAgents`, `Image.sessions` and `Image.entityLabels` wait for the scan, the agent, the session and the label stories and keep the not implemented answer | `internal/api/rest/images/handler.go`, `internal/api/graphql/resolver/image.resolvers.go` |
