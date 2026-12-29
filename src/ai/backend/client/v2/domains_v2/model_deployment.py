"""V2 REST SDK client for the model deployment domain."""

from __future__ import annotations

from uuid import UUID

from ai.backend.client.v2.base_domain import BaseDomainClient
from ai.backend.common.dto.manager.v2.model_deployment.request import (
    CreateModelDeploymentInput,
    TerminateModelDeploymentInput,
    UpdateModelDeploymentInput,
)
from ai.backend.common.dto.manager.v2.model_deployment.response import ModelDeploymentNode

_PATH = "/v2/model-deployments"


class V2ModelDeploymentClient(BaseDomainClient):
    """SDK client for the model deployment REST v2 endpoints."""

    async def create(self, body: CreateModelDeploymentInput) -> ModelDeploymentNode:
        return await self._client.typed_request(
            "POST", _PATH, request=body, response_model=ModelDeploymentNode
        )

    async def get(self, model_deployment_id: UUID) -> ModelDeploymentNode:
        return await self._client.typed_request(
            "GET", f"{_PATH}/{model_deployment_id}", response_model=ModelDeploymentNode
        )

    async def update(
        self, model_deployment_id: UUID, body: UpdateModelDeploymentInput
    ) -> ModelDeploymentNode:
        return await self._client.typed_request(
            "PATCH",
            f"{_PATH}/{model_deployment_id}",
            request=body,
            response_model=ModelDeploymentNode,
        )

    async def terminate(
        self, model_deployment_id: UUID, body: TerminateModelDeploymentInput
    ) -> ModelDeploymentNode:
        return await self._client.typed_request(
            "POST",
            f"{_PATH}/{model_deployment_id}/terminate",
            request=body,
            response_model=ModelDeploymentNode,
        )

    async def purge(self, model_deployment_id: UUID) -> ModelDeploymentNode:
        return await self._client.typed_request(
            "POST", f"{_PATH}/{model_deployment_id}/purge", response_model=ModelDeploymentNode
        )
