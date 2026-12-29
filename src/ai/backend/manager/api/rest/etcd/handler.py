"""Etcd configuration handler using the new ApiHandler pattern.

All handlers use typed parameters (``BodyParam``, ``QueryParam``,
``RequestCtx``) that are automatically extracted by ``_wrap_api_handler``,
and responses are returned as ``APIResponse`` objects.
"""

from __future__ import annotations

import logging
from http import HTTPStatus
from typing import Final

from ai.backend.common.api_handlers import APIResponse, BodyParam, QueryParam
from ai.backend.common.dto.manager.etcd.request import (
    DeleteConfigRequest,
    GetConfigRequest,
    GetResourceMetadataQuery,
    SetConfigRequest,
)
from ai.backend.common.dto.manager.etcd.response import (
    ConfigResultResponse,
    OkResultResponse,
    ResourceMetadataResponse,
    ResourceSlotsResponse,
    VfolderTypesResponse,
)
from ai.backend.common.dto.manager.resource.response import ContainerRegistriesResponse
from ai.backend.logging.structured import StructuredLogger
from ai.backend.manager.dto.context import UserContext
from ai.backend.manager.services.container_registry.actions.get_container_registries import (
    GetContainerRegistriesAction,
)
from ai.backend.manager.services.container_registry.processors import ContainerRegistryProcessors
from ai.backend.manager.services.etcd_config.actions.delete_config import DeleteConfigAction
from ai.backend.manager.services.etcd_config.actions.get_config import GetConfigAction
from ai.backend.manager.services.etcd_config.actions.get_resource_metadata import (
    GetResourceMetadataAction,
)
from ai.backend.manager.services.etcd_config.actions.get_resource_slots import (
    GetResourceSlotsAction,
)
from ai.backend.manager.services.etcd_config.actions.get_vfolder_types import GetVfolderTypesAction
from ai.backend.manager.services.etcd_config.actions.set_config import SetConfigAction
from ai.backend.manager.services.etcd_config.processors import EtcdConfigProcessors

log: Final = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]


class EtcdHandler:
    """Etcd configuration API handler with constructor-injected dependencies."""

    def __init__(
        self,
        *,
        container_registry: ContainerRegistryProcessors,
        etcd_config: EtcdConfigProcessors,
    ) -> None:
        self._container_registry = container_registry
        self._etcd_config = etcd_config

    # ------------------------------------------------------------------
    # GET /config/resource-slots
    # ------------------------------------------------------------------

    async def get_resource_slots(self) -> APIResponse:
        action = GetResourceSlotsAction()
        result = await self._etcd_config.get_resource_slots.run(action)
        resp = ResourceSlotsResponse(root=result.slots)
        return APIResponse.build(HTTPStatus.OK, resp)

    # ------------------------------------------------------------------
    # GET /config/resource-slots/details
    # ------------------------------------------------------------------

    async def get_resource_metadata(
        self,
        query: QueryParam[GetResourceMetadataQuery],
    ) -> APIResponse:
        params = query.parsed
        action = GetResourceMetadataAction(sgroup=params.sgroup)
        result = await self._etcd_config.get_resource_metadata.run(action)
        resp = ResourceMetadataResponse(root=result.metadata)
        return APIResponse.build(HTTPStatus.OK, resp)

    # ------------------------------------------------------------------
    # GET /config/vfolder-types
    # ------------------------------------------------------------------

    async def get_vfolder_types(self) -> APIResponse:
        action = GetVfolderTypesAction()
        result = await self._etcd_config.get_vfolder_types.run(action)
        resp = VfolderTypesResponse(root=result.types)
        return APIResponse.build(HTTPStatus.OK, resp)

    # ------------------------------------------------------------------
    # GET /config/docker-registries  (deprecated)
    # ------------------------------------------------------------------

    async def get_docker_registries(self, ctx: UserContext) -> APIResponse:
        log.trace("deprecated docker registries api called")
        result = await self._container_registry.get_container_registries.run(
            GetContainerRegistriesAction()
        )
        return APIResponse.build(HTTPStatus.OK, ContainerRegistriesResponse(root=result.registries))

    # ------------------------------------------------------------------
    # POST /config/get  (superadmin)
    # ------------------------------------------------------------------

    async def get_config(
        self,
        body: BodyParam[GetConfigRequest],
        ctx: UserContext,
    ) -> APIResponse:
        """Raw etcd key-value read.

        .. warning::

           When reading with ``prefix=True``, simple string-prefix matching
           is used.  Prefer dedicated CRUD APIs when possible.
        """
        params = body.parsed
        action = GetConfigAction(key=params.key, prefix=params.prefix)
        result = await self._etcd_config.get_config.run(action)
        return APIResponse.build(HTTPStatus.OK, ConfigResultResponse(result=result.result))

    # ------------------------------------------------------------------
    # POST /config/set  (superadmin)
    # ------------------------------------------------------------------

    async def set_config(
        self,
        body: BodyParam[SetConfigRequest],
        ctx: UserContext,
    ) -> APIResponse:
        """Raw etcd key-value write."""
        params = body.parsed
        action = SetConfigAction(key=params.key, value=params.value)
        await self._etcd_config.set_config.run(action)
        return APIResponse.build(HTTPStatus.OK, OkResultResponse())

    # ------------------------------------------------------------------
    # POST /config/delete  (superadmin)
    # ------------------------------------------------------------------

    async def delete_config(
        self,
        body: BodyParam[DeleteConfigRequest],
        ctx: UserContext,
    ) -> APIResponse:
        """Raw etcd key-value delete.

        .. warning::

           When deleting with ``prefix=True``, simple string-prefix matching
           is used.  This may delete sibling keys unexpectedly.
        """
        params = body.parsed
        action = DeleteConfigAction(key=params.key, prefix=params.prefix)
        await self._etcd_config.delete_config.run(action)
        return APIResponse.build(HTTPStatus.OK, OkResultResponse())
