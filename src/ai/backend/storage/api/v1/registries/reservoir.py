from __future__ import annotations

import logging
from http import HTTPStatus
from typing import TYPE_CHECKING
from uuid import UUID

from aiohttp import web

from ai.backend.common.api_handlers import (
    APIResponse,
    BodyParam,
    api_handler,
)
from ai.backend.common.dto.storage.request import (
    ReservoirImportModelsReq,
    StorageMappingResolverData,
)
from ai.backend.common.dto.storage.response import (
    ReservoirImportModelsResponse,
)
from ai.backend.logging.structured import StructuredLogger
from ai.backend.storage.data.storage.types import StorageMappingResolver
from ai.backend.storage.services.artifacts.reservoir import (
    ReservoirService,
    ReservoirServiceArgs,
    create_reservoir_import_pipeline,
)
from ai.backend.storage.utils import log_client_api_entry

if TYPE_CHECKING:
    from ai.backend.storage.context import RootContext

log = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]


class ReservoirRegistryAPIHandler:
    _reservoir_service: ReservoirService
    _storage_mapping_resolver: StorageMappingResolver

    def __init__(
        self,
        reservoir_service: ReservoirService,
        storage_mapping_resolver: StorageMappingResolver,
    ) -> None:
        self._reservoir_service = reservoir_service
        self._storage_mapping_resolver = storage_mapping_resolver

    @api_handler
    async def import_models(
        self,
        body: BodyParam[ReservoirImportModelsReq],
    ) -> APIResponse:
        """
        Import multiple models to storage in batch.
        """
        await log_client_api_entry(log, "import_models", None)

        storage_step_mappings = self._storage_mapping_resolver.resolve(
            StorageMappingResolverData(
                storage_step_mappings=body.parsed.storage_step_mappings,
                storage_step_target_mappings=body.parsed.storage_step_target_mappings,
            ),
        )

        pipeline = create_reservoir_import_pipeline(
            storage_pool=self._reservoir_service._storage_pool,
            registry_configs=self._reservoir_service._reservoir_registry_configs,
            storage_step_mappings=storage_step_mappings,
            transfer_manager=self._reservoir_service._transfer_manager,
            artifact_verifier_ctx=self._reservoir_service._artifact_verifier_ctx,
            event_producer=self._reservoir_service._event_producer,
            manager_client_pool=self._reservoir_service._manager_client_pool,
            redis_client=self._reservoir_service._redis_client,
            source_bucket=body.parsed.source_bucket,
        )

        task_id = await self._reservoir_service.import_models_batch(
            registry_name=body.parsed.registry_name,
            models=body.parsed.models,
            storage_step_mappings=storage_step_mappings,
            pipeline=pipeline,
            artifact_revision_ids=[UUID(rev_id) for rev_id in body.parsed.artifact_revision_ids],
            storage_prefix=body.parsed.storage_prefix,
        )

        return APIResponse.build(
            status_code=HTTPStatus.ACCEPTED,
            response_model=ReservoirImportModelsResponse(task_id=task_id),
        )


def create_app(ctx: RootContext) -> web.Application:
    app = web.Application()
    app["ctx"] = ctx
    app["prefix"] = "v1/registries/reservoir"

    reservoir_service = ReservoirService(
        ReservoirServiceArgs(
            background_task_manager=ctx.background_task_manager,
            event_producer=ctx.event_producer,
            storage_pool=ctx.storage_pool,
            reservoir_registry_configs=ctx.manager_client_pool.registry_configs,
            artifact_verifier_ctx=ctx.artifact_verifier_ctx,
            manager_client_pool=ctx.manager_client_pool,
            redis_client=ctx.valkey_artifact_client,
        )
    )
    storage_mapping_resolver = StorageMappingResolver(ctx.volume_pool)
    reservoir_api_handler = ReservoirRegistryAPIHandler(
        reservoir_service=reservoir_service,
        storage_mapping_resolver=storage_mapping_resolver,
    )

    app.router.add_route("POST", "/import", reservoir_api_handler.import_models)

    return app
