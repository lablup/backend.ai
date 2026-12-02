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
    model_mount_destination: str = "/models"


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


_GPU_DEVICE_SUFFIX = ".device"
_GPU_SHARES_SUFFIX = ".shares"


def requested_gpu_count(resource_slots: Mapping[str, str]) -> int | None:
    """The whole GPUs a resource request names.

    The sum of the ``*.device`` slots (``cuda.device``). ``None`` when only a ``*.shares``
    slot is requested, which is a fraction of a device and not a count. 0 when there is
    neither.
    """
    devices = [q for n, q in resource_slots.items() if n.endswith(_GPU_DEVICE_SUFFIX)]
    if not devices:
        if any(n.endswith(_GPU_SHARES_SUFFIX) for n in resource_slots):
            return None
        return 0
    total = Decimal(0)
    for quantity in devices:
        try:
            total += Decimal(str(quantity))
        except InvalidOperation:
            continue
    return int(total)
