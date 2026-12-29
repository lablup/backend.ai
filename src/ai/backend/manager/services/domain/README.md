# Domain Service

## Overview

A domain is the top-level scope that users, projects and resources are created under. This package holds
the domain actions, their processors (`DomainProcessors`) and `DomainService`.

`DomainService` implements only the operations that ops (`repositories/ops/`) does not cover. The other
operations run straight against ops.

## Operations

An operation on one domain takes the domain id (`DomainID`). `lookup_name` and `bulk_lookup_names` turn a
domain name into that id.

| Processor | Action | Runs in |
|---|---|---|
| `create` | `CreateDomainAction` | `DomainService.create`: registers the domain together with its model-store project in one transaction |
| `get` | `GetDomainAction` | ops |
| `bulk_get_ids` | `BulkGetDomainsAction` | ops |
| `lookup_name` | `LookupDomainAction` | ops |
| `bulk_lookup_names` | `BulkLookupDomainsAction` | ops |
| `scoped_search` | `ScopedSearchDomainsAction` | ops |
| `global_search` | `GlobalSearchDomainsAction` | ops |
| `update` | `UpdateDomainAction` | ops |
| `delete` | `DeleteDomainAction` | ops: marks the domain as deleted and keeps the row |
| `restore` | `RestoreDomainAction` | ops: brings a deleted domain back |
| `purge` | `PurgeDomainAction` | `DomainService.purge`: removes the domain and the kernel rows it left in one transaction |
| `partial_bulk_update` | `PartialBulkUpdateDomainsAction` | ops |
| `partial_bulk_delete` | `PartialBulkDeleteDomainsAction` | ops |
| `partial_bulk_restore` | `PartialBulkRestoreDomainsAction` | ops |
| `update_container_registry_relations` | `UpdateDomainContainerRegistryRelationsAction` | `DomainService`: sets the container registries the domain may use |
| `scoped_search_container_registry_relations` | `ScopedSearchDomainContainerRegistryRelationsAction` | `DomainService` |
| `global_search_container_registry_relations` | `GlobalSearchDomainContainerRegistryRelationsAction` | `DomainService` |

A `partial_bulk_*` operation handles each domain separately and returns the failures with the results.

## Usage

```python
created = await processors.domain.create.run(
    CreateDomainAction(
        creator=DomainCreator(
            name="development",
            total_resource_slots=ResourceSlot({"cpu": 100, "mem": "200g"}),
        ),
    )
)

await processors.domain.update.run(
    UpdateDomainAction(
        updater=DomainUpdater(
            domain_id=domain_id,
            description=TriState.update("Development environment"),
        ),
    )
)
```

`DomainUpdater` changes only the fields that are set. It rejects a domain that is being purged.

## Related documents

- [KNOWLEDGE.md](KNOWLEDGE.md): why each operation has its shape
- Row and specs: `src/ai/backend/manager/models/domain/`
- Repository: `src/ai/backend/manager/repositories/domain/repository.py`
- [Services layer](../README.md)
- Tests: `tests/scenario/bai_scenario/manager/domain/`, `tests/component/domain/`
