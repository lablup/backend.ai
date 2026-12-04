from __future__ import annotations

import logging

from ai.backend.logging.structured import StructuredLogger
from ai.backend.manager.actions.v2.ops.result import CreatedEntityOpsResult
from ai.backend.manager.data.domain.types import DomainData
from ai.backend.manager.repositories.domain.repository import DomainRepository
from ai.backend.manager.services.domain.actions.create_domain import CreateDomainAction
from ai.backend.manager.services.domain.actions.global_search_container_registry_relations import (
    GlobalSearchDomainContainerRegistryRelationsAction,
    GlobalSearchDomainContainerRegistryRelationsActionResult,
)
from ai.backend.manager.services.domain.actions.purge_domain import (
    PurgeDomainAction,
    PurgeDomainActionResult,
)
from ai.backend.manager.services.domain.actions.scoped_search_container_registry_relations import (
    ScopedSearchDomainContainerRegistryRelationsAction,
    ScopedSearchDomainContainerRegistryRelationsActionResult,
)
from ai.backend.manager.services.domain.actions.update_container_registry_relations import (
    UpdateDomainContainerRegistryRelationsAction,
    UpdateDomainContainerRegistryRelationsActionResult,
)

log = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]


class DomainService:
    _repository: DomainRepository

    def __init__(self, repository: DomainRepository) -> None:
        self._repository = repository

    async def create(self, action: CreateDomainAction) -> CreatedEntityOpsResult[DomainData]:
        """Register a domain. Not the generic create: a domain is registered with a
        model-store project, in the same transaction."""
        return CreatedEntityOpsResult(
            data=await self._repository.create_domain(action.to_creator())
        )

    async def update_container_registry_relations(
        self, action: UpdateDomainContainerRegistryRelationsAction
    ) -> UpdateDomainContainerRegistryRelationsActionResult:
        change = await self._repository.update_container_registry_relations(
            action.domain_id, action.registry_ids
        )
        return UpdateDomainContainerRegistryRelationsActionResult(
            linked=change.linked, unlinked=change.unlinked
        )

    async def scoped_search_container_registry_relations(
        self, action: ScopedSearchDomainContainerRegistryRelationsAction
    ) -> ScopedSearchDomainContainerRegistryRelationsActionResult:
        result = await self._repository.scoped_search_container_registry_relations(action.searcher)
        return ScopedSearchDomainContainerRegistryRelationsActionResult(
            items=result.items,
            total_count=result.total_count,
            has_next_page=result.has_next_page,
            has_previous_page=result.has_previous_page,
        )

    async def global_search_container_registry_relations(
        self, action: GlobalSearchDomainContainerRegistryRelationsAction
    ) -> GlobalSearchDomainContainerRegistryRelationsActionResult:
        result = await self._repository.global_search_container_registry_relations(action.searcher)
        return GlobalSearchDomainContainerRegistryRelationsActionResult(
            items=result.items,
            total_count=result.total_count,
            has_next_page=result.has_next_page,
            has_previous_page=result.has_previous_page,
        )

    async def purge(self, action: PurgeDomainAction) -> PurgeDomainActionResult:
        domain_data = await self._repository.purge_domain(action.domain_id, action.name)
        return PurgeDomainActionResult(domain_data=domain_data)
