"""The assigned amount calculator (filled in by BAI-1852)."""

from __future__ import annotations

from typing import override

from ai.backend.common.data.model_deployment.memory_estimate import (
    AssignedMemory,
    EstimateReason,
    EstimateReasonCode,
)
from ai.backend.manager.services.deployment.memory_estimate.calculator import (
    AssignedMemoryCalculator,
    AssignedMemoryQuery,
    AssignedMemoryResult,
    requested_gpu_count,
)


class NotComputedAssignedMemoryCalculator(AssignedMemoryCalculator):
    @override
    async def calculate(self, query: AssignedMemoryQuery) -> AssignedMemoryResult:
        return AssignedMemoryResult(
            memory=AssignedMemory(requested_gpu_count=requested_gpu_count(query.resource_slots)),
            reasons=[EstimateReason(EstimateReasonCode.ASSIGNED_MEMORY_NOT_COMPUTED)],
        )
