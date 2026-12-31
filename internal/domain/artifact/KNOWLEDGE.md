---
name: v2-artifact-import-decisions
type: decision-table
description: "Decisions of artifacts: default storage of an import, import of a private or gated model, one active import per model, search of readable artifact registries"
scope: internal/domain/artifact
keywords: [artifact, artifact registry, importArtifactModel, readableArtifactRegistries, artifact_storages]
sources:
  - internal/domain/artifact
  - internal/store/api/artifactregistry/scan.go
  - internal/store/api/artifactregistry/search.go
  - internal/store/api/artifactregistry/queries.sql
  - internal/store/api/artifactrevision/ops.go
  - internal/store/api/artifactrevision/queries.sql
  - internal/store/api/artifactstorage/specs.go
  - internal/store/api/artifactstorage/ops.go
  - internal/store/api/artifactstorage/queries.sql
  - internal/store/worker/artifactrevision
  - internal/store/worker/artifactregistryscan
  - internal/store/api/pipeline/readable.go
  - seeds/manager/role_preset
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
updated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
status: stable
---

# Artifact import and artifact registry decisions

An artifact is brought in from an external registry into a storage. These are the decisions of the import and of reading the registries.

## Import and readable registries

| Decision | Where it is fixed |
|---|---|
| An import of an artifact revision with no vfolder goes to the first namespace of the storage whose `artifact_storages.is_default` is true. The partial unique index `uq_artifact_storages_is_default` limits the default to one. A create or an update that sets `is_default` to true takes an advisory lock (before any row lock; in a bulk update the true item runs first as a single `Update` of its own that takes it, and the items that leave `is_default` out commit separately without it), clears the mark of the former default in the same transaction, and names the storage that lost the mark in the audit targets. Of concurrent requests the later one wins. Changing `is_default` needs the global permission of a create beside the UPDATE of the storage, and a bulk update with more than one true item is invalid input. false clears the mark of that storage only. With no default, or a default with no namespace, the import is invalid input that asks for a vfolder. | `migrations/0066_artifact_storage_default.sql`, `internal/store/api/artifactstorage/specs.go`, `internal/store/api/artifactrevision/ops.go` |
| The import of one model (`importArtifactModel`) can read a private or gated model with the credential of the caller and writes the result to shared places. Three accepted risks: (1) the readme and the metadata are written to the shared `artifacts` and `artifact_revisions` rows, so every reader of the artifact sees them; (2) with no `targetVfolderId` the files go to the default storage that every reader of the artifact shares; (3) the scan stays in the scan list of the registry, so a reader of the registry sees the model id through `ListScans`. The choice to leave `targetVfolderId` optional stays. The API descriptions say so | `internal/store/worker/artifactregistryscan/import.go`, `api/openapi/artifact-registries.yaml` |
| An import of a model is limited to one active one per (registry, model) (`uq_artifact_registry_scans_active_import`), and a second request for the same model is a Conflict with the code `artifact-registry-scan_create_conflict`. A scan of the whole registry, an import and an import of another model do not block each other. `user_owner` has the five operations of `credential`, so a user makes a credential of its own scope, and `manager seed apply` again reaches the existing roles, so no migration is needed | `migrations/0076_artifact_model_import.sql`, `seeds/manager/role_preset/user-owner.yaml`, `internal/store/api/artifactregistry/scan.go` , `internal/store/api/artifactregistry/store_test.go` |
| The search of the registries a user may read, `readableArtifactRegistries` (REST `POST /v2/artifact-registries/readable/search`), returns only the registries the caller holds READ on, with the filter `ArtifactRegistryFilter` (`type` included). A registry has no parent scope, so `ListUnder` and `scopedX` do not apply: `pipeline.ReadReadable` decides the ids with `Gate.Unrestricted` (a superadmin and a monitor read all) and `Gate.Bulk` (any other caller: the ids of the registries of the filter that it holds READ on) and limits the search with `search.In`. No READ is an empty page, not a 403, and the input page is checked for an empty result too. The candidate ids are read in pages of the search maximum (100). `adminArtifactRegistries` is unchanged | `internal/store/api/pipeline/readable.go`, `internal/store/api/artifactregistry/search.go` |

## An import is a scan the worker settles

- The READ of the credential an artifact revision import names (`import_credential_id`) is checked when the import is requested only. Later a user may lose the READ and the import still pulls with it. A foreign key (ON DELETE RESTRICT) and the credential purge keep the credential while a revision names it.
- The import of one model (`importArtifactModel`) is a scan row that names the one model and holds the credential (`artifact_registry_scans.credential_id`), the import mark and the target vfolder. The gate is the READ of the registry, the READ of the credential and, for a vfolder, its UPDATE; no permission of the artifact is asked, because the worker makes it. `finish_scan` of the worker writes `desired_state=available` and `import_credential_id` in the same transaction when the revision is scanned and has no request, and keeps `artifact_revision_id` on the scan. The revision is picked by `artifactregistry.PickModelRevision`, the import is decided by `artifactrevision.CheckImportAfterScan` and the files are placed by `artifactrevision.PlaceImport`, which the import of the API uses too. A revision that is available, in progress, waiting for an approval or with a request is left as it is and the scan is succeeded. A report with other than one revision to import, a soft deleted artifact, no default storage, or a vfolder that was asked for and is gone (`target_vfolder_requested` is true and `target_vfolder_id` is NULL) fails the scan. A settled scan clears `credential_id`, so the credential purge does not wait for it. An import is limited to one active one per (registry, model), the model id without regard to case (`uq_artifact_registry_scans_active_import`). A second request for the same model is a Conflict with the code `artifact-registry-scan_create_conflict`, which differs from the other Conflict (`artifact-registry_update_conflict`). Another model, another user and a scan of the whole registry do not block each other; a scan of the whole registry is one active scan that is not an import. The apply of a report upserts the artifact and the revision by (registry, name) and (artifact, version) (a missing one is added, an existing one gets its readme and source times changed, and the last writer wins) and an import locks the revision with `FOR UPDATE`, so scans that run together do not delete or break each other's rows. `user_owner` has the five operations of `credential`, so a user makes a credential of its own scope; `manager seed apply` again reaches the existing roles, so no migration is needed.
