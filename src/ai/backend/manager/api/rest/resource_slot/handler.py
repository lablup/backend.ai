"""Resource Slot Type handler class using constructor dependency injection."""

from __future__ import annotations

import logging
from http import HTTPStatus
from typing import TYPE_CHECKING, Final

from ai.backend.common.api_handlers import APIResponse, BodyParam, PathParam
from ai.backend.common.dto.manager.resource_slot.request import (
    ResourceSlotTypePathParam,
    SearchResourceSlotTypesRequest,
)
from ai.backend.common.dto.manager.resource_slot.response import (
    GetResourceSlotTypeResponse,
    PaginationInfo,
    SearchResourceSlotTypesResponse,
)
from ai.backend.logging.structured import StructuredLogger
from ai.backend.manager.models.resource_slot.scopes import PublicResourceSlotTypeTarget
from ai.backend.manager.models.specs.searcher import ScopedSearcher
from ai.backend.manager.services.resource_slot.actions.get import GetResourceSlotTypeAction
from ai.backend.manager.services.resource_slot.actions.lookup import (
    LookupResourceSlotTypeAction,
)
from ai.backend.manager.services.resource_slot.actions.scoped_search_resource_slot_types import (
    ScopedSearchResourceSlotTypesAction,
)

from .adapter import ResourceSlotAdapter

if TYPE_CHECKING:
    from ai.backend.manager.services.resource_slot.processors import ResourceSlotProcessors

log: Final = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]


class ResourceSlotHandler:
    """Resource Slot Type API handler with constructor-injected dependencies."""

    def __init__(self, *, resource_slot: ResourceSlotProcessors) -> None:
        self._resource_slot = resource_slot
        self._adapter = ResourceSlotAdapter()

    async def search_resource_slot_types(
        self,
        body: BodyParam[SearchResourceSlotTypesRequest],
    ) -> APIResponse:
        """Search resource slot types with filters, orders, and pagination."""

        searcher = self._adapter.build_searcher(body.parsed)

        action_result = await self._resource_slot.scoped_search_resource_slot_types.run(
            ScopedSearchResourceSlotTypesAction(
                searcher=ScopedSearcher(
                    scopes=[PublicResourceSlotTypeTarget()], used_by=(), searcher=searcher
                )
            )
        )

        resp = SearchResourceSlotTypesResponse(
            items=[self._adapter.convert_to_dto(item) for item in action_result.items],
            pagination=PaginationInfo(
                total=action_result.total_count,
                offset=body.parsed.offset,
                limit=body.parsed.limit,
            ),
        )
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=resp)

    async def get_resource_slot_type(
        self,
        path: PathParam[ResourceSlotTypePathParam],
    ) -> APIResponse:
        """Get a single resource slot type by slot_name."""
        slot_name = path.parsed.slot_name

        resolved = await self._resource_slot.lookup_resource_slot_type.run(
            LookupResourceSlotTypeAction(slot_name=slot_name)
        )
        action_result = await self._resource_slot.get_resource_slot_type.run(
            GetResourceSlotTypeAction(slot_type_id=resolved.entity_id())
        )

        resp = GetResourceSlotTypeResponse(
            item=self._adapter.convert_to_dto(action_result.data),
        )
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=resp)
