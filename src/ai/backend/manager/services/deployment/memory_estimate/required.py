"""The required amount calculator (filled in by BAI-1851)."""

from __future__ import annotations

from typing import override

from ai.backend.common.data.model_deployment.memory_estimate import (
    EstimateReason,
    EstimateReasonCode,
    RequiredMemory,
)
from ai.backend.manager.services.deployment.memory_estimate.calculator import (
    RequiredMemoryCalculator,
    RequiredMemoryQuery,
    RequiredMemoryResult,
)


class NotComputedRequiredMemoryCalculator(RequiredMemoryCalculator):
    @override
    async def calculate(self, query: RequiredMemoryQuery) -> RequiredMemoryResult:
        return RequiredMemoryResult(
            memory=RequiredMemory(),
            reasons=[EstimateReason(EstimateReasonCode.REQUIRED_MEMORY_NOT_COMPUTED)],
        )
