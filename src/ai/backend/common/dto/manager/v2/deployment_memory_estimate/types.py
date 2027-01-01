"""
Common types of the deployment memory estimate (v2).
"""

from __future__ import annotations

from pydantic import Field

from ai.backend.common.api_handlers import BaseResponseModel
from ai.backend.common.data.model_deployment.memory_estimate import (
    EstimateReasonCode,
    MemoryVerdict,
)
from ai.backend.common.dto.manager.v2.common import BinarySizeInfo

__all__ = (
    "AssignedMemoryInfo",
    "EngineSettingsInfo",
    "EstimateReasonCode",
    "EstimateReasonInfo",
    "EstimateReasonValueInfo",
    "GpuCountInfo",
    "MemoryVerdict",
    "RequiredMemoryInfo",
)


class EngineSettingsInfo(BaseResponseModel):
    model_path: str | None = Field(description="Model path the engine loads.")
    gpu_memory_utilization: float = Field(
        description="Share of the GPU memory the engine uses (0 to 1)."
    )
    tensor_parallel: int = Field(description="Tensor parallel size.")
    pipeline_parallel: int = Field(description="Pipeline parallel size.")
    data_parallel: int = Field(description="Data parallel size.")
    max_length: int | None = Field(description="Maximum sequence length, if set.")
    dtype: str = Field(description="Data type of the weights.")
    kv_cache_dtype: str = Field(description="Data type of the KV cache.")
    quantization: str | None = Field(description="Quantization method, if set.")


class RequiredMemoryInfo(BaseResponseModel):
    weights_bytes: BinarySizeInfo | None = Field(description="Memory for the weights.")
    kv_cache_bytes: BinarySizeInfo | None = Field(description="Memory for the KV cache.")
    total_bytes: BinarySizeInfo | None = Field(description="Total memory the model needs.")
    per_gpu_bytes: BinarySizeInfo | None = Field(description="Memory the model needs on each GPU.")


class AssignedMemoryInfo(BaseResponseModel):
    per_gpu_min_bytes: BinarySizeInfo | None = Field(
        description="Smallest GPU memory a replica gets, across the candidate agents."
    )
    per_gpu_max_bytes: BinarySizeInfo | None = Field(
        description="Largest GPU memory a replica gets, across the candidate agents."
    )
    usable_per_gpu_bytes: BinarySizeInfo | None = Field(
        description="Smallest assigned memory per GPU multiplied by the utilization."
    )


class GpuCountInfo(BaseResponseModel):
    requested: int | None = Field(
        description="GPUs the resource request names. Null for a fractional (shares) request."
    )
    engine: int = Field(
        description="GPUs the engine uses: tensor parallel x pipeline parallel x data parallel."
    )


class EstimateReasonValueInfo(BaseResponseModel):
    key: str = Field(description="Name of the value.")
    value: str = Field(description="The value.")


class EstimateReasonInfo(BaseResponseModel):
    code: EstimateReasonCode = Field(description="Reason code. The client picks the text by code.")
    values: list[EstimateReasonValueInfo] = Field(description="Values the reason carries.")
