"""The estimator ties the engine settings, both calculators and the verdict together."""

from __future__ import annotations

from datetime import UTC, datetime
from typing import override
from unittest.mock import AsyncMock, MagicMock
from uuid import UUID, uuid4

import pytest

from ai.backend.common.data.entity.image import ImageID
from ai.backend.common.data.entity.runtime_variant import RuntimeVariantID
from ai.backend.common.data.entity.runtime_variant_preset import RuntimeVariantPresetID
from ai.backend.common.data.entity.vfolder import VFolderUUID
from ai.backend.common.data.model_deployment.memory_estimate import (
    AssignedMemory,
    EstimateReasonCode,
    MemoryEstimate,
    MemoryVerdict,
    RequiredMemory,
)
from ai.backend.common.dto.manager.v2.runtime_variant_preset.types import (
    PresetTarget,
    PresetValueType,
)
from ai.backend.manager.data.deployment.creator import ModelRevisionCreator, VFolderMountsCreator
from ai.backend.manager.data.deployment.types import ExecutionSpec, RevisionDraft
from ai.backend.manager.data.runtime_variant_preset.types import (
    RuntimeVariantPresetData,
    RuntimeVariantPresetValueData,
)
from ai.backend.manager.errors.storage import VFolderNotFound
from ai.backend.manager.services.deployment.memory_estimate.calculator import (
    AssignedMemoryCalculator,
    AssignedMemoryQuery,
    AssignedMemoryResult,
    RequiredMemoryCalculator,
    RequiredMemoryQuery,
    RequiredMemoryResult,
)
from ai.backend.manager.services.deployment.memory_estimate.estimator import (
    DeploymentMemoryEstimator,
)

GiB = 1024**3
VARIANT = RuntimeVariantID(uuid4())


class _FixedRequired(RequiredMemoryCalculator):
    def __init__(self, per_gpu_bytes: int | None) -> None:
        self._per_gpu_bytes = per_gpu_bytes

    @override
    async def calculate(self, query: RequiredMemoryQuery) -> RequiredMemoryResult:
        return RequiredMemoryResult(
            memory=RequiredMemory(per_gpu_bytes=self._per_gpu_bytes), reasons=[]
        )


class _FixedAssigned(AssignedMemoryCalculator):
    def __init__(self, per_gpu_bytes: int | None) -> None:
        self._per_gpu_bytes = per_gpu_bytes

    @override
    async def calculate(self, query: AssignedMemoryQuery) -> AssignedMemoryResult:
        gpus = int(query.resource_slots.get("cuda.device", "0"))
        return AssignedMemoryResult(
            memory=AssignedMemory(
                requested_gpu_count=gpus,
                per_gpu_min_bytes=self._per_gpu_bytes,
                per_gpu_max_bytes=self._per_gpu_bytes,
            ),
            reasons=[],
        )


def _preset(name: str, default: str | None) -> RuntimeVariantPresetData:
    return RuntimeVariantPresetData(
        id=RuntimeVariantPresetID(uuid4()),
        runtime_variant_id=VARIANT,
        name=name,
        description=None,
        rank=0,
        preset_target=PresetTarget.ARGS,
        value_type=PresetValueType.STR,
        default_value=default,
        key=f"--{name}",
        required=False,
        added_version=None,
        deprecated_version=None,
        category=None,
        ui_type=None,
        display_name=None,
        ui_option=None,
        created_at=datetime(2024, 1, 1, tzinfo=UTC),
        updated_at=None,
    )


@pytest.fixture
def presets() -> list[RuntimeVariantPresetData]:
    return [
        _preset("gpu-memory-utilization", "0.9"),
        _preset("tensor-parallel-size", "1"),
        _preset("pipeline-parallel-size", "1"),
        _preset("data-parallel-size", "1"),
    ]


@pytest.fixture
def revision() -> ModelRevisionCreator:
    return ModelRevisionCreator(
        image_id=ImageID(uuid4()),
        mounts=VFolderMountsCreator(
            model_vfolder_id=VFolderUUID(uuid4()),
            model_definition_path=None,
            model_mount_destination="/models",
            extra_mounts=[],
            model_mount_perm=None,
        ),
        execution=ExecutionSpec(runtime_variant_id=VARIANT),
    )


def _estimator(
    presets: list[RuntimeVariantPresetData],
    *,
    slots: dict[str, str],
    values: list[RuntimeVariantPresetValueData] | None = None,
    required: RequiredMemoryCalculator | None = None,
    assigned: AssignedMemoryCalculator | None = None,
    repository: MagicMock | None = None,
) -> DeploymentMemoryEstimator:
    repository = repository or MagicMock()
    if not isinstance(repository.resolve_user_vfolder_permissions, AsyncMock):
        repository.resolve_user_vfolder_permissions = AsyncMock(return_value={})
    reader = MagicMock()
    reader.read_for_deployment_revision = AsyncMock(
        return_value=[RevisionDraft(resource_slots=slots, runtime_variant_preset_values=values)]
    )
    preset_repository = MagicMock()
    preset_repository.get_by_runtime_variant = AsyncMock(return_value=presets)
    return DeploymentMemoryEstimator(
        repository,
        preset_repository,
        required_calculator=required,
        assigned_calculator=assigned,
        draft_reader=reader,
    )


async def _estimate(
    estimator: DeploymentMemoryEstimator, revision: ModelRevisionCreator
) -> MemoryEstimate:
    return await estimator.estimate(
        requester_id=uuid4(),
        resource_group_name="default",
        designated_agent_ids=[],
        revision=revision,
    )


class TestDeploymentMemoryEstimator:
    async def test_calculators_decide_the_verdict(
        self, presets: list[RuntimeVariantPresetData], revision: ModelRevisionCreator
    ) -> None:
        estimator = _estimator(
            presets,
            slots={"cuda.device": "1"},
            required=_FixedRequired(10 * GiB),
            assigned=_FixedAssigned(24 * GiB),
        )
        estimate = await _estimate(estimator, revision)
        assert estimate.verdict == MemoryVerdict.SUFFICIENT

    async def test_utilization_from_the_preset_value_scales_the_usable_amount(
        self, presets: list[RuntimeVariantPresetData], revision: ModelRevisionCreator
    ) -> None:
        utilization = next(p for p in presets if p.name == "gpu-memory-utilization")
        estimator = _estimator(
            presets,
            slots={"cuda.device": "1"},
            values=[RuntimeVariantPresetValueData(preset_id=utilization.id, value="0.8")],
            required=_FixedRequired(10 * GiB),
            assigned=_FixedAssigned(20 * GiB),
        )
        estimate = await _estimate(estimator, revision)
        assert estimate.engine.gpu_memory_utilization == 0.8
        assert estimate.usable_per_gpu_bytes == pytest.approx(0.8 * 20 * GiB, abs=1)

    async def test_one_gpu_with_tensor_parallel_two_is_insufficient(
        self, presets: list[RuntimeVariantPresetData], revision: ModelRevisionCreator
    ) -> None:
        tensor_parallel = next(p for p in presets if p.name == "tensor-parallel-size")
        estimator = _estimator(
            presets,
            slots={"cuda.device": "1"},
            values=[RuntimeVariantPresetValueData(preset_id=tensor_parallel.id, value="2")],
            required=_FixedRequired(10 * GiB),
            assigned=_FixedAssigned(24 * GiB),
        )
        estimate = await _estimate(estimator, revision)
        assert estimate.verdict == MemoryVerdict.INSUFFICIENT
        assert EstimateReasonCode.TOO_FEW_GPUS in {r.code for r in estimate.reasons}

    async def test_not_computed_calculators_give_unknown_with_reason_codes(
        self, presets: list[RuntimeVariantPresetData], revision: ModelRevisionCreator
    ) -> None:
        estimate = await _estimate(_estimator(presets, slots={"cuda.device": "1"}), revision)
        assert estimate.verdict == MemoryVerdict.UNKNOWN
        assert estimate.assigned.requested_gpu_count == 1
        assert {r.code for r in estimate.reasons} == {
            EstimateReasonCode.REQUIRED_MEMORY_NOT_COMPUTED,
            EstimateReasonCode.ASSIGNED_MEMORY_NOT_COMPUTED,
            EstimateReasonCode.REQUIRED_MEMORY_MISSING,
            EstimateReasonCode.ASSIGNED_MEMORY_MISSING,
        }

    async def test_a_vfolder_the_caller_cannot_read_is_refused_as_in_creation(
        self, presets: list[RuntimeVariantPresetData], revision: ModelRevisionCreator
    ) -> None:
        repository = MagicMock()
        repository.resolve_user_vfolder_permissions = AsyncMock(
            side_effect=VFolderNotFound("not accessible")
        )
        estimator = _estimator(presets, slots={}, repository=repository)
        with pytest.raises(VFolderNotFound):
            await _estimate(estimator, revision)

    async def test_the_model_and_extra_vfolders_are_checked_for_the_requester(
        self, presets: list[RuntimeVariantPresetData], revision: ModelRevisionCreator
    ) -> None:
        repository = MagicMock()
        repository.resolve_user_vfolder_permissions = AsyncMock(return_value={})
        requester = UUID(int=7)
        estimator = _estimator(presets, slots={}, repository=repository)
        await estimator.estimate(
            requester_id=requester,
            resource_group_name="default",
            designated_agent_ids=[],
            revision=revision,
        )
        repository.resolve_user_vfolder_permissions.assert_awaited_once_with(
            requester, [revision.mounts.model_vfolder_id]
        )
