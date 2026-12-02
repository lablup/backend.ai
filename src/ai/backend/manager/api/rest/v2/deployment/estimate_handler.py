"""REST v2 handler for the deployment memory estimate."""

from __future__ import annotations

from http import HTTPStatus
from typing import TYPE_CHECKING

from ai.backend.common.api_handlers import APIResponse, BodyParam
from ai.backend.common.dto.manager.v2.deployment_memory_estimate.request import (
    EstimateDeploymentMemoryInput,
)
from ai.backend.manager.dto.context import UserContext

if TYPE_CHECKING:
    from ai.backend.manager.api.adapters.deployment_memory_estimate.adapter import (
        DeploymentMemoryEstimateAdapter,
    )


class V2DeploymentMemoryEstimateHandler:
    """REST v2 handler for ``POST /deployments/estimate-memory``."""

    def __init__(self, *, adapter: DeploymentMemoryEstimateAdapter) -> None:
        self._adapter = adapter

    async def estimate_memory(
        self,
        user_ctx: UserContext,
        body: BodyParam[EstimateDeploymentMemoryInput],
    ) -> APIResponse:
        """Estimate the memory a deployment revision needs, before it is created."""
        result = await self._adapter.estimate(body.parsed, requester_id=user_ctx.user_uuid)
        return APIResponse.build(status_code=HTTPStatus.OK, response_model=result)
