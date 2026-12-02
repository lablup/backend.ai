"""The assigned amount calculator: the GPU memory a replica gets (BAI-1852).

Rules: see KNOWLEDGE.md.
"""

from __future__ import annotations

from collections.abc import Mapping
from decimal import Decimal, InvalidOperation
from typing import override

from ai.backend.common.data.model_deployment.memory_estimate import (
    AssignedMemory,
    EstimateReason,
    EstimateReasonCode,
)
from ai.backend.manager.services.deployment.memory_estimate.assigned_sources import (
    GpuMemorySource,
    MemoryPerShareSource,
)
from ai.backend.manager.services.deployment.memory_estimate.calculator import (
    AssignedMemoryCalculator,
    AssignedMemoryQuery,
    AssignedMemoryResult,
    requested_gpu_count,
)

__all__ = (
    "NotComputedAssignedMemoryCalculator",
    "ResourceRequestAssignedMemoryCalculator",
)

_DEVICE_SUFFIX = ".device"
_SHARES_SUFFIX = ".shares"


class NotComputedAssignedMemoryCalculator(AssignedMemoryCalculator):
    @override
    async def calculate(self, query: AssignedMemoryQuery) -> AssignedMemoryResult:
        return AssignedMemoryResult(
            memory=AssignedMemory(requested_gpu_count=requested_gpu_count(query.resource_slots)),
            reasons=[EstimateReason(EstimateReasonCode.ASSIGNED_MEMORY_NOT_COMPUTED)],
        )


def _plugin_of(resource_slots: Mapping[str, str], suffix: str) -> str | None:
    """The accelerator plugin prefix of the first slot ending with ``suffix``."""
    for name in resource_slots:
        if name.endswith(suffix):
            return name.removesuffix(suffix)
    return None


def _shares(resource_slots: Mapping[str, str]) -> Decimal:
    total = Decimal(0)
    for name, quantity in resource_slots.items():
        if not name.endswith(_SHARES_SUFFIX):
            continue
        try:
            total += Decimal(str(quantity))
        except InvalidOperation:
            continue
    return total


def _unknown(
    count: int | None, code: EstimateReasonCode, values: Mapping[str, str]
) -> AssignedMemoryResult:
    return AssignedMemoryResult(
        memory=AssignedMemory(requested_gpu_count=count),
        reasons=[EstimateReason(code, values)],
    )


class ResourceRequestAssignedMemoryCalculator(AssignedMemoryCalculator):
    _gpu_memory: GpuMemorySource
    _memory_per_share: MemoryPerShareSource

    def __init__(self, gpu_memory: GpuMemorySource, memory_per_share: MemoryPerShareSource) -> None:
        self._gpu_memory = gpu_memory
        self._memory_per_share = memory_per_share

    @override
    async def calculate(self, query: AssignedMemoryQuery) -> AssignedMemoryResult:
        count = requested_gpu_count(query.resource_slots)
        if query.cluster_size >= 2:
            return _unknown(
                count,
                EstimateReasonCode.CLUSTER_SIZE_UNSUPPORTED,
                {"cluster_size": str(query.cluster_size)},
            )
        if count is None:
            return await self._from_shares(query)
        if count == 0:
            return AssignedMemoryResult(memory=AssignedMemory(requested_gpu_count=0), reasons=[])
        return await self._from_devices(query, count)

    async def _from_devices(self, query: AssignedMemoryQuery, count: int) -> AssignedMemoryResult:
        plugin = _plugin_of(query.resource_slots, _DEVICE_SUFFIX)
        memory = await self._gpu_memory.device_memory_bytes(
            query.resource_group_name, query.designated_agent_ids, f"{plugin}_mem"
        )
        if not memory:
            return _unknown(
                count,
                EstimateReasonCode.NO_GPU_MEMORY_REPORTED,
                {"resource_group": query.resource_group_name},
            )
        return AssignedMemoryResult(
            memory=AssignedMemory(
                requested_gpu_count=count,
                per_gpu_min_bytes=min(memory),
                per_gpu_max_bytes=max(memory),
            ),
            reasons=[],
        )

    async def _from_shares(self, query: AssignedMemoryQuery) -> AssignedMemoryResult:
        plugin = _plugin_of(query.resource_slots, _SHARES_SUFFIX) or ""
        engine = query.engine
        if engine.tensor_parallel >= 2 or engine.pipeline_parallel >= 2:
            return _unknown(
                None,
                EstimateReasonCode.SHARES_WITH_MODEL_PARALLEL,
                {
                    "tensor_parallel": str(engine.tensor_parallel),
                    "pipeline_parallel": str(engine.pipeline_parallel),
                },
            )
        unit_mem = await self._memory_per_share.memory_per_share_bytes(plugin)
        if unit_mem is None:
            return _unknown(None, EstimateReasonCode.MEMORY_PER_SHARE_MISSING, {"plugin": plugin})
        assigned = int(_shares(query.resource_slots) * unit_mem)
        return AssignedMemoryResult(
            memory=AssignedMemory(
                requested_gpu_count=None,
                per_gpu_min_bytes=assigned,
                per_gpu_max_bytes=assigned,
            ),
            reasons=[],
        )
