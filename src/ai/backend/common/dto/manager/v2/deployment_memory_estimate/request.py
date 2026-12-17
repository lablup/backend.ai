"""
Request DTOs of the deployment memory estimate (v2).
"""

from __future__ import annotations

from uuid import UUID

from pydantic import Field

from ai.backend.common.api_handlers import BaseRequestModel
from ai.backend.common.data.entity.resource_group import ResourceGroupName
from ai.backend.common.dto.manager.v2.deployment.request import CreateRevisionInput


class EstimateDeploymentMemoryInput(BaseRequestModel):
    """Input of the deployment memory estimate: the deployment information and its revision."""

    project_id: UUID = Field(description="Project ID the deployment is created in.")
    resource_group_name: ResourceGroupName = Field(
        description="Resource group the replicas run in."
    )
    designated_agent_ids: list[UUID] | None = Field(
        default=None,
        description=(
            "UUIDs of the agents the route sessions are placed on. Each must belong to the"
            " resource group."
        ),
    )
    revision: CreateRevisionInput = Field(
        description="The revision to estimate, the same input as deployment creation."
    )
