"""The verdict of the deployment memory estimate is a pure function of its inputs."""

from __future__ import annotations

import pytest

from ai.backend.common.data.model_deployment.memory_estimate import (
    AssignedMemory,
    EngineSettings,
    EstimateReason,
    EstimateReasonCode,
    MemoryVerdict,
    RequiredMemory,
)
from ai.backend.manager.services.deployment.memory_estimate.calculator import requested_gpu_count
from ai.backend.manager.services.deployment.memory_estimate.verdict import decide_verdict

GiB = 1024**3


def _engine(
    *,
    utilization: float = 0.9,
    tp: int = 1,
    pp: int = 1,
    dp: int = 1,
) -> EngineSettings:
    return EngineSettings(
        model_path=None,
        gpu_memory_utilization=utilization,
        tensor_parallel=tp,
        pipeline_parallel=pp,
        data_parallel=dp,
        max_length=None,
        dtype="auto",
        kv_cache_dtype="auto",
        quantization=None,
    )


def _codes(reasons: list[EstimateReason]) -> set[EstimateReasonCode]:
    return {reason.code for reason in reasons}


class TestMemoryVerdictThresholds:
    @pytest.mark.parametrize(
        ("required_gib", "expected"),
        [
            (10, MemoryVerdict.SUFFICIENT),
            (20, MemoryVerdict.TIGHT),
            (30, MemoryVerdict.INSUFFICIENT),
        ],
    )
    def test_per_gpu_required_against_usable(
        self, required_gib: int, expected: MemoryVerdict
    ) -> None:
        result = decide_verdict(
            RequiredMemory(per_gpu_bytes=required_gib * GiB),
            AssignedMemory(
                requested_gpu_count=1,
                per_gpu_min_bytes=24 * GiB,
                per_gpu_max_bytes=24 * GiB,
            ),
            _engine(utilization=0.9),
        )
        assert result.verdict == expected
        assert result.reasons == []

    def test_boundaries_are_inclusive(self) -> None:
        engine = _engine(utilization=1.0)
        assigned = AssignedMemory(requested_gpu_count=1, per_gpu_min_bytes=100)
        assert decide_verdict(RequiredMemory(per_gpu_bytes=90), assigned, engine).verdict == (
            MemoryVerdict.SUFFICIENT
        )
        assert decide_verdict(RequiredMemory(per_gpu_bytes=91), assigned, engine).verdict == (
            MemoryVerdict.TIGHT
        )
        assert decide_verdict(RequiredMemory(per_gpu_bytes=100), assigned, engine).verdict == (
            MemoryVerdict.TIGHT
        )
        assert decide_verdict(RequiredMemory(per_gpu_bytes=101), assigned, engine).verdict == (
            MemoryVerdict.INSUFFICIENT
        )

    def test_usable_amount_is_utilization_times_smallest_assigned(self) -> None:
        result = decide_verdict(
            RequiredMemory(per_gpu_bytes=1 * GiB),
            AssignedMemory(
                requested_gpu_count=1,
                per_gpu_min_bytes=20 * GiB,
                per_gpu_max_bytes=40 * GiB,
            ),
            _engine(utilization=0.8),
        )
        assert result.usable_per_gpu_bytes == pytest.approx(0.8 * 20 * GiB, abs=1)

    def test_assigned_difference_by_agent_uses_the_minimum(self) -> None:
        result = decide_verdict(
            RequiredMemory(per_gpu_bytes=30 * GiB),
            AssignedMemory(
                requested_gpu_count=1,
                per_gpu_min_bytes=24 * GiB,
                per_gpu_max_bytes=80 * GiB,
            ),
            _engine(utilization=1.0),
        )
        assert result.verdict == MemoryVerdict.INSUFFICIENT


class TestMemoryVerdictGpuCount:
    def test_too_few_gpus_is_insufficient(self) -> None:
        result = decide_verdict(
            RequiredMemory(per_gpu_bytes=1 * GiB),
            AssignedMemory(requested_gpu_count=1, per_gpu_min_bytes=24 * GiB),
            _engine(tp=2),
        )
        assert result.verdict == MemoryVerdict.INSUFFICIENT
        assert EstimateReasonCode.TOO_FEW_GPUS in _codes(result.reasons)

    def test_too_few_gpus_is_insufficient_even_when_memory_is_unknown(self) -> None:
        result = decide_verdict(
            RequiredMemory(),
            AssignedMemory(requested_gpu_count=1),
            _engine(tp=2),
        )
        assert result.verdict == MemoryVerdict.INSUFFICIENT
        assert _codes(result.reasons) == {EstimateReasonCode.TOO_FEW_GPUS}

    def test_engine_gpu_count_is_the_product_of_the_parallel_sizes(self) -> None:
        result = decide_verdict(
            RequiredMemory(per_gpu_bytes=1 * GiB),
            AssignedMemory(requested_gpu_count=3, per_gpu_min_bytes=24 * GiB),
            _engine(tp=2, pp=2),
        )
        assert result.verdict == MemoryVerdict.INSUFFICIENT
        reason = next(r for r in result.reasons if r.code == EstimateReasonCode.TOO_FEW_GPUS)
        assert reason.values == {"requested_gpu_count": "3", "engine_gpu_count": "4"}

    def test_unused_gpus_add_a_reason_without_changing_the_verdict(self) -> None:
        result = decide_verdict(
            RequiredMemory(per_gpu_bytes=10 * GiB),
            AssignedMemory(requested_gpu_count=4, per_gpu_min_bytes=24 * GiB),
            _engine(tp=2),
        )
        assert result.verdict == MemoryVerdict.SUFFICIENT
        assert _codes(result.reasons) == {EstimateReasonCode.UNUSED_GPUS}


class TestMemoryVerdictUnknown:
    def test_missing_assigned_amount(self) -> None:
        result = decide_verdict(
            RequiredMemory(per_gpu_bytes=10 * GiB),
            AssignedMemory(requested_gpu_count=1),
            _engine(),
        )
        assert result.verdict == MemoryVerdict.UNKNOWN
        assert result.usable_per_gpu_bytes is None
        assert _codes(result.reasons) == {EstimateReasonCode.ASSIGNED_MEMORY_MISSING}

    def test_missing_required_amount(self) -> None:
        result = decide_verdict(
            RequiredMemory(),
            AssignedMemory(requested_gpu_count=1, per_gpu_min_bytes=24 * GiB),
            _engine(),
        )
        assert result.verdict == MemoryVerdict.UNKNOWN
        assert _codes(result.reasons) == {EstimateReasonCode.REQUIRED_MEMORY_MISSING}

    def test_both_missing_names_both(self) -> None:
        result = decide_verdict(RequiredMemory(), AssignedMemory(requested_gpu_count=1), _engine())
        assert result.verdict == MemoryVerdict.UNKNOWN
        assert _codes(result.reasons) == {
            EstimateReasonCode.REQUIRED_MEMORY_MISSING,
            EstimateReasonCode.ASSIGNED_MEMORY_MISSING,
        }


class TestFractionalGpuRequest:
    def test_shares_request_is_judged_by_memory(self) -> None:
        result = decide_verdict(
            RequiredMemory(per_gpu_bytes=10 * GiB),
            AssignedMemory(requested_gpu_count=None, per_gpu_min_bytes=24 * GiB),
            _engine(utilization=0.9),
        )
        assert result.verdict == MemoryVerdict.SUFFICIENT
        assert result.reasons == []

    def test_shares_request_with_missing_amounts_is_unknown_without_too_few_gpus(self) -> None:
        result = decide_verdict(
            RequiredMemory(), AssignedMemory(requested_gpu_count=None), _engine()
        )
        assert result.verdict == MemoryVerdict.UNKNOWN
        assert EstimateReasonCode.TOO_FEW_GPUS not in _codes(result.reasons)

    def test_no_gpu_slot_is_too_few_gpus(self) -> None:
        count = requested_gpu_count({"cpu": "4", "mem": "8g"})
        assert count == 0
        result = decide_verdict(
            RequiredMemory(per_gpu_bytes=1 * GiB),
            AssignedMemory(requested_gpu_count=count, per_gpu_min_bytes=24 * GiB),
            _engine(),
        )
        assert result.verdict == MemoryVerdict.INSUFFICIENT
        assert EstimateReasonCode.TOO_FEW_GPUS in _codes(result.reasons)


class TestRequestedGpuCount:
    def test_device_slots_are_summed(self) -> None:
        assert requested_gpu_count({"cuda.device": "2", "cpu": "4"}) == 2

    def test_shares_only_has_no_whole_device_count(self) -> None:
        assert requested_gpu_count({"cuda.shares": "2.5", "cpu": "4"}) is None

    def test_a_device_slot_wins_over_shares(self) -> None:
        assert requested_gpu_count({"cuda.device": "1", "cuda.shares": "0.5"}) == 1
