"""Data shapes of the deployment memory estimate (BAI-1850).

The engine settings, the required amount, the assigned amount, the verdict and the
reason codes. Shared by the manager (calculators, verdict) and the v2 DTOs.
"""

from __future__ import annotations

import enum
from collections.abc import Mapping
from dataclasses import dataclass, field

__all__ = (
    "AssignedMemory",
    "EngineSettings",
    "EstimateReason",
    "EstimateReasonCode",
    "MemoryEstimate",
    "MemoryVerdict",
    "RequiredMemory",
)


class MemoryVerdict(enum.StrEnum):
    SUFFICIENT = "sufficient"
    TIGHT = "tight"
    INSUFFICIENT = "insufficient"
    UNKNOWN = "unknown"


class EstimateReasonCode(enum.StrEnum):
    """Why a verdict is what it is. The WebUI picks the text by code."""

    REQUIRED_MEMORY_NOT_COMPUTED = "required_memory_not_computed"
    ASSIGNED_MEMORY_NOT_COMPUTED = "assigned_memory_not_computed"
    REQUIRED_MEMORY_MISSING = "required_memory_missing"
    ASSIGNED_MEMORY_MISSING = "assigned_memory_missing"
    TOO_FEW_GPUS = "too_few_gpus"
    UNUSED_GPUS = "unused_gpus"
    MODEL_OUTSIDE_VFOLDER = "model_outside_vfolder"
    NO_WEIGHT_FILE = "no_weight_file"
    WEIGHT_FILE_NOT_CHOSEN = "weight_file_not_chosen"
    KV_CACHE_NOT_COUNTED = "kv_cache_not_counted"
    ATTENTION_NOT_COUNTABLE = "attention_not_countable"


@dataclass(frozen=True)
class EstimateReason:
    code: EstimateReasonCode
    values: Mapping[str, str] = field(default_factory=dict)


@dataclass(frozen=True)
class EngineSettings:
    """The engine arguments the estimate reads, resolved from the runtime variant presets."""

    model_path: str | None
    gpu_memory_utilization: float
    tensor_parallel: int
    pipeline_parallel: int
    data_parallel: int
    max_length: int | None
    dtype: str
    kv_cache_dtype: str
    quantization: str | None

    @property
    def engine_gpu_count(self) -> int:
        """The GPUs the engine uses: tensor parallel x pipeline parallel x data parallel."""
        return self.tensor_parallel * self.pipeline_parallel * self.data_parallel


@dataclass(frozen=True)
class RequiredMemory:
    """What the model needs, in bytes. ``None`` is a value that could not be computed."""

    weights_bytes: int | None = None
    kv_cache_bytes: int | None = None
    total_bytes: int | None = None
    per_gpu_bytes: int | None = None


@dataclass(frozen=True)
class AssignedMemory:
    """What the replica gets per GPU, in bytes. ``None`` is a value that could not be computed.

    ``requested_gpu_count`` is ``None`` when the request is not a whole-device count: a
    ``*.shares`` slot and no ``*.device`` slot.
    """

    requested_gpu_count: int | None
    per_gpu_min_bytes: int | None = None
    per_gpu_max_bytes: int | None = None


@dataclass(frozen=True)
class MemoryEstimate:
    """The estimate: the settings it read, both amounts, the usable amount and the verdict."""

    engine: EngineSettings
    required: RequiredMemory
    assigned: AssignedMemory
    usable_per_gpu_bytes: int | None
    verdict: MemoryVerdict
    reasons: tuple[EstimateReason, ...]
