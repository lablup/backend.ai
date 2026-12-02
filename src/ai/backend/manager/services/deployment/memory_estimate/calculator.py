"""Calculator interfaces of the deployment memory estimate.

The required amount (what the model needs) and the assigned amount (what the replica
gets) are computed by separate parts; each returns its result with the reasons it
could not compute a value.
"""

from __future__ import annotations

from abc import ABC, abstractmethod
from collections.abc import Mapping, Sequence
from dataclasses import dataclass
from decimal import Decimal, InvalidOperation
from uuid import UUID

from ai.backend.common.data.model_deployment.memory_estimate import (
    AssignedMemory,
    EngineSettings,
    EstimateReason,
    RequiredMemory,
)

__all__ = (
    "AssignedMemoryCalculator",
    "AssignedMemoryQuery",
    "AssignedMemoryResult",
    "RequiredMemoryCalculator",
    "RequiredMemoryQuery",
    "RequiredMemoryResult",
    "requested_gpu_count",
)


@dataclass(frozen=True)
class RequiredMemoryQuery:
    model_vfolder_id: UUID
    model_vfolder_subpath: str | None
    engine: EngineSettings


@dataclass(frozen=True)
class RequiredMemoryResult:
    memory: RequiredMemory
    reasons: Sequence[EstimateReason]


@dataclass(frozen=True)
class AssignedMemoryQuery:
    resource_group_name: str
    designated_agent_ids: Sequence[UUID]
    resource_slots: Mapping[str, str]
    engine: EngineSettings


@dataclass(frozen=True)
class AssignedMemoryResult:
    memory: AssignedMemory
    reasons: Sequence[EstimateReason]


class RequiredMemoryCalculator(ABC):
    @abstractmethod
    async def calculate(self, query: RequiredMemoryQuery) -> RequiredMemoryResult:
        raise NotImplementedError


class AssignedMemoryCalculator(ABC):
    @abstractmethod
    async def calculate(self, query: AssignedMemoryQuery) -> AssignedMemoryResult:
        raise NotImplementedError


_GPU_SLOT_SUFFIX = ".device"


def requested_gpu_count(resource_slots: Mapping[str, str]) -> int:
    """The GPUs a resource request names: the sum of its ``*.device`` slots (``cuda.device``)."""
    total = Decimal(0)
    for name, quantity in resource_slots.items():
        if not name.endswith(_GPU_SLOT_SUFFIX):
            continue
        try:
            total += Decimal(str(quantity))
        except InvalidOperation:
            continue
    return int(total)
