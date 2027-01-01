---
name: store-app-config
type: design-rationale
description: "App config definition, allow list item and fragment: rejected inputs and the merged read"
scope: internal/store/api/appconfig
keywords: [appconfig, fragment, allow list, ReadMerged, ReadPublic]
sources:
  - internal/store/api/appconfig/allowlist.go
  - internal/store/api/appconfig/definition.go
  - internal/store/api/appconfig/fragment.go
  - internal/store/api/appconfig/queries.sql
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
status: draft
---

# app config store

The three entities of app config in one package. Background across packages is in the [store layout](../../KNOWLEDGE.md).

## The app config entities share a package

- The entities of one app config topic share a package (`store/api/appconfig`, `domain/appconfig`): app config definition, allow list item and fragment. One store type serves each entity.
- A fragment create by name with no definition of that name is `InvalidInput` (400), a wrong reference in the body. The lookup is `:many` so that no row does not become `NotFound`.
- An allow list item create with a definition id that does not exist is `InvalidInput` (400) through the foreign key violation.
- A fragment create for a definition with no allow list item answers `InvalidInput` with a message.
- The merged read of app configs (`ReadMerged`) asks the gate in the user scope of the requester through `pipeline.Read` and reads from the standby. The read that needs no login (`ReadPublic`) implements the `PublicReader` of `pipeline.ReadPublic` itself. A public row has a NULL scope id, so the statement of `PublicSearch` (a scope id equal to the public singleton) does not match it, and the read is a merge query of the public fragments only.
