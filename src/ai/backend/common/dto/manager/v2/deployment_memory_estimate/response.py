"""
Response DTOs of the deployment memory estimate (v2).
"""

from __future__ import annotations

from pydantic import Field

from ai.backend.common.api_handlers import BaseResponseModel
from ai.backend.common.data.model_deployment.memory_estimate import MemoryVerdict
from ai.backend.common.dto.manager.v2.deployment_memory_estimate.types import (
    AssignedMemoryInfo,
    EngineSettingsInfo,
    EstimateReasonInfo,
    GpuCountInfo,
    RequiredMemoryInfo,
)


class DeploymentMemoryEstimateNode(BaseResponseModel):
    """The memory a deployment revision needs, what a replica gets and the verdict."""

    engine_settings: EngineSettingsInfo = Field(
        description="The engine settings the estimate read."
    )
    required: RequiredMemoryInfo = Field(description="Memory the model needs.")
    gpu_count: GpuCountInfo = Field(description="Requested GPUs and GPUs the engine uses.")
    assigned: AssignedMemoryInfo = Field(description="Memory a replica gets per GPU.")
    verdict: MemoryVerdict = Field(description="Whether the assigned memory fits the model.")
    reasons: list[EstimateReasonInfo] = Field(description="Reasons of the verdict, as codes.")
