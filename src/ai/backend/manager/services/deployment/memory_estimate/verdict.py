"""The verdict of the deployment memory estimate, a pure function of its inputs.

Thresholds and formulas: see KNOWLEDGE.md.
"""

from __future__ import annotations

from dataclasses import dataclass

from ai.backend.common.data.model_deployment.memory_estimate import (
    AssignedMemory,
    EngineSettings,
    EstimateReason,
    EstimateReasonCode,
    MemoryVerdict,
    RequiredMemory,
)

SUFFICIENT_RATIO = 0.9
"""Required per GPU up to this share of the usable amount is sufficient. A margin
estimated for activations and runtime overhead, not a measurement."""

__all__ = (
    "SUFFICIENT_RATIO",
    "VerdictResult",
    "decide_verdict",
)


@dataclass(frozen=True)
class VerdictResult:
    verdict: MemoryVerdict
    usable_per_gpu_bytes: int | None
    reasons: list[EstimateReason]


def decide_verdict(
    required: RequiredMemory,
    assigned: AssignedMemory,
    engine: EngineSettings,
) -> VerdictResult:
    reasons: list[EstimateReason] = []
    usable: int | None = None
    if assigned.per_gpu_min_bytes is not None:
        usable = round(assigned.per_gpu_min_bytes * engine.gpu_memory_utilization)

    requested = assigned.requested_gpu_count
    if requested is not None:
        engine_gpus = engine.engine_gpu_count
        gpu_values = {
            "requested_gpu_count": str(requested),
            "engine_gpu_count": str(engine_gpus),
        }
        if requested > engine_gpus:
            reasons.append(EstimateReason(EstimateReasonCode.UNUSED_GPUS, gpu_values))
        if requested < engine_gpus:
            reasons.append(EstimateReason(EstimateReasonCode.TOO_FEW_GPUS, gpu_values))
            return VerdictResult(MemoryVerdict.INSUFFICIENT, usable, reasons)

    if required.per_gpu_bytes is None:
        reasons.append(EstimateReason(EstimateReasonCode.REQUIRED_MEMORY_MISSING))
    if usable is None:
        reasons.append(EstimateReason(EstimateReasonCode.ASSIGNED_MEMORY_MISSING))
    if required.per_gpu_bytes is None or usable is None:
        return VerdictResult(MemoryVerdict.UNKNOWN, usable, reasons)

    if required.per_gpu_bytes <= usable * SUFFICIENT_RATIO:
        verdict = MemoryVerdict.SUFFICIENT
    elif required.per_gpu_bytes <= usable:
        verdict = MemoryVerdict.TIGHT
    else:
        verdict = MemoryVerdict.INSUFFICIENT
    return VerdictResult(verdict, usable, reasons)
