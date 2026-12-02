"""The assigned amount, asserted through the estimator's public result."""

from __future__ import annotations

from collections.abc import Collection
from datetime import UTC, datetime
from typing import override
from unittest.mock import AsyncMock, MagicMock
from uuid import UUID, uuid4

import pytest

from ai.backend.common.data.entity.image import ImageID
from ai.backend.common.data.entity.project import ProjectID
from ai.backend.common.data.entity.runtime_variant import RuntimeVariantID
from ai.backend.common.data.entity.runtime_variant_preset import RuntimeVariantPresetID
from ai.backend.common.data.entity.vfolder import VFolderUUID
from ai.backend.common.data.model_deployment.memory_estimate import (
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
from ai.backend.manager.services.deployment.actions.estimate_memory import (
    EstimateDeploymentMemoryAction,
)
from ai.backend.manager.services.deployment.memory_estimate.assigned import (
    ResourceRequestAssignedMemoryCalculator,
)
from ai.backend.manager.services.deployment.memory_estimate.assigned_sources import (
    GpuMemorySource,
    MemoryPerShareSource,
    device_memory_from_live_stat,
)
from ai.backend.manager.services.deployment.memory_estimate.calculator import (
    RequiredMemoryCalculator,
    RequiredMemoryQuery,
    RequiredMemoryResult,
)
from ai.backend.manager.services.deployment.memory_estimate.estimator import (
    DeploymentMemoryEstimator,
)
from ai.backend.manager.services.deployment.service import DeploymentService
from ai.backend.manager.sokovan.deployment.revision_draft.reader import RevisionDraftReader

GiB = 1024**3
VARIANT = RuntimeVariantID(uuid4())
AGENT_SMALL = uuid4()
AGENT_LARGE = uuid4()


class _FakeGpuMemory(GpuMemorySource):
    """GPU totals by agent; a group name with no entry has no alive agent."""

    def __init__(self, groups: dict[str, dict[UUID, list[int]]]) -> None:
        self._groups = groups
        self.metric_keys: list[str] = []

    @override
    async def device_memory_bytes(
        self,
        resource_group_name: str,
        designated_agent_ids: Collection[UUID],
        memory_metric_key: str,
    ) -> list[int]:
        self.metric_keys.append(memory_metric_key)
        agents = self._groups.get(resource_group_name, {})
        designated = set(designated_agent_ids)
        return [
            memory
            for agent_id, gpus in agents.items()
            if not designated or agent_id in designated
            for memory in gpus
        ]


class _FakeMemoryPerShare(MemoryPerShareSource):
    def __init__(self, unit_mem: dict[str, int]) -> None:
        self._unit_mem = unit_mem

    @override
    async def memory_per_share_bytes(self, plugin: str) -> int | None:
        return self._unit_mem.get(plugin)


class _FixedRequired(RequiredMemoryCalculator):
    def __init__(self, per_gpu_bytes: int | None) -> None:
        self._per_gpu_bytes = per_gpu_bytes

    @override
    async def calculate(self, query: RequiredMemoryQuery) -> RequiredMemoryResult:
        return RequiredMemoryResult(
            memory=RequiredMemory(per_gpu_bytes=self._per_gpu_bytes), reasons=[]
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
        _preset("gpu-memory-utilization", "1.0"),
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


async def _estimate(
    presets: list[RuntimeVariantPresetData],
    revision: ModelRevisionCreator,
    *,
    slots: dict[str, str],
    gpu_memory: GpuMemorySource,
    unit_mem: dict[str, int] | None = None,
    parallel: dict[str, str] | None = None,
    cluster_size: int | None = None,
    designated: list[UUID] | None = None,
    required_per_gpu: int | None = 10 * GiB,
) -> MemoryEstimate:
    repository = MagicMock()
    repository.resolve_user_vfolder_permissions = AsyncMock(return_value={})
    values = [
        RuntimeVariantPresetValueData(preset_id=p.id, value=parallel[p.name])
        for p in presets
        if parallel and p.name in parallel
    ]
    reader = MagicMock()
    reader.read_for_deployment_revision = AsyncMock(
        return_value=[
            RevisionDraft(
                resource_slots=slots,
                runtime_variant_preset_values=values,
                cluster_size=cluster_size,
            )
        ]
    )
    preset_repository = MagicMock()
    preset_repository.get_by_runtime_variant = AsyncMock(return_value=presets)
    estimator = DeploymentMemoryEstimator(
        repository,
        preset_repository,
        required_calculator=_FixedRequired(required_per_gpu),
        assigned_calculator=ResourceRequestAssignedMemoryCalculator(
            gpu_memory, _FakeMemoryPerShare(unit_mem or {})
        ),
        draft_reader=reader,
    )
    return await estimator.estimate(
        requester_id=uuid4(),
        resource_group_name="gpu",
        designated_agent_ids=designated or [],
        revision=revision,
    )


def _codes(estimate: MemoryEstimate) -> list[EstimateReasonCode]:
    return [r.code for r in estimate.reasons]


class TestDeviceRequest:
    async def test_same_size_gpus_give_equal_min_and_max(
        self, presets: list[RuntimeVariantPresetData], revision: ModelRevisionCreator
    ) -> None:
        gpu_memory = _FakeGpuMemory({"gpu": {AGENT_SMALL: [24 * GiB, 24 * GiB]}})
        estimate = await _estimate(
            presets,
            revision,
            slots={"cuda.device": "2"},
            gpu_memory=gpu_memory,
            parallel={"tensor-parallel-size": "2"},
        )
        assert estimate.assigned.per_gpu_min_bytes == 24 * GiB
        assert estimate.assigned.per_gpu_max_bytes == 24 * GiB
        assert estimate.assigned.requested_gpu_count == 2
        assert estimate.verdict == MemoryVerdict.SUFFICIENT
        assert gpu_memory.metric_keys == ["cuda_mem"]

    async def test_mixed_agents_give_min_and_max_and_the_verdict_uses_the_min(
        self, presets: list[RuntimeVariantPresetData], revision: ModelRevisionCreator
    ) -> None:
        gpu_memory = _FakeGpuMemory({"gpu": {AGENT_SMALL: [24 * GiB], AGENT_LARGE: [80 * GiB]}})
        estimate = await _estimate(
            presets,
            revision,
            slots={"cuda.device": "1"},
            gpu_memory=gpu_memory,
            required_per_gpu=30 * GiB,
        )
        assert estimate.assigned.per_gpu_min_bytes == 24 * GiB
        assert estimate.assigned.per_gpu_max_bytes == 80 * GiB
        assert estimate.usable_per_gpu_bytes == 24 * GiB
        assert estimate.verdict == MemoryVerdict.INSUFFICIENT

    async def test_designated_agents_limit_the_gpus(
        self, presets: list[RuntimeVariantPresetData], revision: ModelRevisionCreator
    ) -> None:
        gpu_memory = _FakeGpuMemory({"gpu": {AGENT_SMALL: [24 * GiB], AGENT_LARGE: [80 * GiB]}})
        estimate = await _estimate(
            presets,
            revision,
            slots={"cuda.device": "1"},
            gpu_memory=gpu_memory,
            designated=[AGENT_LARGE],
        )
        assert estimate.assigned.per_gpu_min_bytes == 80 * GiB
        assert estimate.assigned.per_gpu_max_bytes == 80 * GiB

    async def test_a_group_without_gpu_memory_is_unknown(
        self, presets: list[RuntimeVariantPresetData], revision: ModelRevisionCreator
    ) -> None:
        estimate = await _estimate(
            presets, revision, slots={"cuda.device": "1"}, gpu_memory=_FakeGpuMemory({})
        )
        assert estimate.verdict == MemoryVerdict.UNKNOWN
        assert estimate.assigned.per_gpu_min_bytes is None
        assert estimate.assigned.requested_gpu_count == 1
        assert EstimateReasonCode.NO_GPU_MEMORY_REPORTED in _codes(estimate)

    async def test_cluster_size_two_is_unknown(
        self, presets: list[RuntimeVariantPresetData], revision: ModelRevisionCreator
    ) -> None:
        gpu_memory = _FakeGpuMemory({"gpu": {AGENT_SMALL: [24 * GiB]}})
        estimate = await _estimate(
            presets,
            revision,
            slots={"cuda.device": "1"},
            gpu_memory=gpu_memory,
            cluster_size=2,
        )
        assert estimate.verdict == MemoryVerdict.UNKNOWN
        assert EstimateReasonCode.CLUSTER_SIZE_UNSUPPORTED in _codes(estimate)


class TestSharesRequest:
    async def test_shares_times_memory_per_share(
        self, presets: list[RuntimeVariantPresetData], revision: ModelRevisionCreator
    ) -> None:
        estimate = await _estimate(
            presets,
            revision,
            slots={"cuda.shares": "2.5"},
            gpu_memory=_FakeGpuMemory({}),
            unit_mem={"cuda": 2 * GiB},
        )
        assert estimate.assigned.requested_gpu_count is None
        assert estimate.assigned.per_gpu_min_bytes == 5 * GiB
        assert estimate.assigned.per_gpu_max_bytes == 5 * GiB
        assert estimate.verdict == MemoryVerdict.INSUFFICIENT

    async def test_missing_memory_per_share_is_unknown(
        self, presets: list[RuntimeVariantPresetData], revision: ModelRevisionCreator
    ) -> None:
        estimate = await _estimate(
            presets,
            revision,
            slots={"cuda.shares": "2.5"},
            gpu_memory=_FakeGpuMemory({}),
        )
        assert estimate.verdict == MemoryVerdict.UNKNOWN
        assert EstimateReasonCode.MEMORY_PER_SHARE_MISSING in _codes(estimate)

    async def test_tensor_parallel_two_is_unknown(
        self, presets: list[RuntimeVariantPresetData], revision: ModelRevisionCreator
    ) -> None:
        estimate = await _estimate(
            presets,
            revision,
            slots={"cuda.shares": "2.5"},
            gpu_memory=_FakeGpuMemory({}),
            unit_mem={"cuda": 2 * GiB},
            parallel={"tensor-parallel-size": "2"},
        )
        assert estimate.verdict == MemoryVerdict.UNKNOWN
        assert estimate.assigned.per_gpu_min_bytes is None
        assert EstimateReasonCode.SHARES_WITH_MODEL_PARALLEL in _codes(estimate)


class TestLiveStat:
    def test_reads_the_capacity_per_device(self) -> None:
        stat = {
            "devices": {
                "cuda_mem": {
                    "gpu0": {"current": "1", "capacity": "25769803776"},
                    "gpu1": {"current": "1", "capacity": None},
                }
            }
        }
        assert device_memory_from_live_stat(stat, "cuda_mem") == [24 * GiB]

    def test_missing_measure_or_stat_is_empty(self) -> None:
        assert device_memory_from_live_stat(None, "cuda_mem") == []
        assert device_memory_from_live_stat({"devices": {}}, "cuda_mem") == []


class TestWiring:
    async def test_service_uses_the_given_assigned_calculator(
        self,
        presets: list[RuntimeVariantPresetData],
        revision: ModelRevisionCreator,
        monkeypatch: pytest.MonkeyPatch,
    ) -> None:
        monkeypatch.setattr(
            RevisionDraftReader,
            "read_for_deployment_revision",
            AsyncMock(return_value=[RevisionDraft(resource_slots={"cuda.device": "1"})]),
        )
        deployment_repository = MagicMock()
        deployment_repository.resolve_user_vfolder_permissions = AsyncMock(return_value={})
        preset_repository = MagicMock()
        preset_repository.get_by_runtime_variant = AsyncMock(return_value=presets)
        service = DeploymentService(
            MagicMock(),
            deployment_repository,
            agent_repository=MagicMock(),
            appproxy_client_pool=MagicMock(),
            runtime_variant_preset_repository=preset_repository,
            assigned_memory_calculator=ResourceRequestAssignedMemoryCalculator(
                _FakeGpuMemory({"gpu": {AGENT_SMALL: [24 * GiB]}}), _FakeMemoryPerShare({})
            ),
        )
        result = await service.estimate_memory(
            EstimateDeploymentMemoryAction(
                project_id=ProjectID(uuid4()),
                requester_id=uuid4(),
                resource_group_name="gpu",
                designated_agents=frozenset(),
                revision=revision,
            )
        )
        assert result.estimate.assigned.per_gpu_min_bytes == 24 * GiB
        assert EstimateReasonCode.ASSIGNED_MEMORY_NOT_COMPUTED not in [
            r.code for r in result.estimate.reasons
        ]
