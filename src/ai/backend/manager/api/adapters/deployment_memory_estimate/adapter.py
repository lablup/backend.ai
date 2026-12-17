"""Adapter of the deployment memory estimate, shared by GraphQL and REST v2."""

from __future__ import annotations

from uuid import UUID

from ai.backend.common.data.entity.agent import AgentUUID
from ai.backend.common.data.entity.project import ProjectID
from ai.backend.common.data.entity.runtime_variant_preset import RuntimeVariantPresetID
from ai.backend.common.data.model_deployment.memory_estimate import (
    EstimateReason,
    MemoryEstimate,
)
from ai.backend.common.dto.manager.v2.common import BinarySizeInfo
from ai.backend.common.dto.manager.v2.deployment.request import CreateRevisionInput
from ai.backend.common.dto.manager.v2.deployment_memory_estimate.request import (
    EstimateDeploymentMemoryInput,
)
from ai.backend.common.dto.manager.v2.deployment_memory_estimate.response import (
    DeploymentMemoryEstimateNode,
)
from ai.backend.common.dto.manager.v2.deployment_memory_estimate.types import (
    AssignedMemoryInfo,
    EngineSettingsInfo,
    EstimateReasonInfo,
    EstimateReasonValueInfo,
    GpuCountInfo,
    RequiredMemoryInfo,
)
from ai.backend.common.types import BinarySize
from ai.backend.manager.api.adapters.base import BaseAdapter
from ai.backend.manager.data.deployment.creator import ModelRevisionCreator, VFolderMountsCreator
from ai.backend.manager.data.deployment.types import ExecutionSpec, MountInfo, ResourceSpec
from ai.backend.manager.data.runtime_variant_preset.types import RuntimeVariantPresetValueData
from ai.backend.manager.services.deployment.actions.estimate_memory import (
    EstimateDeploymentMemoryAction,
)
from ai.backend.manager.services.deployment.processors import DeploymentProcessors


class DeploymentMemoryEstimateAdapter(BaseAdapter):
    _deployment: DeploymentProcessors

    def __init__(self, deployment: DeploymentProcessors) -> None:
        self._deployment = deployment

    async def estimate(
        self,
        input: EstimateDeploymentMemoryInput,
        requester_id: UUID,
    ) -> DeploymentMemoryEstimateNode:
        result = await self._deployment.estimate_memory.run(
            EstimateDeploymentMemoryAction(
                project_id=ProjectID(input.project_id),
                requester_id=requester_id,
                resource_group_name=input.resource_group_name,
                designated_agents=frozenset(AgentUUID(a) for a in input.designated_agent_ids or []),
                revision=self._to_revision_creator(input.revision),
            )
        )
        return self._to_node(result.estimate)

    @staticmethod
    def _to_revision_creator(revision: CreateRevisionInput) -> ModelRevisionCreator:
        mount_config = revision.model_mount_config
        return ModelRevisionCreator(
            image_id=revision.image.id,
            resource_spec=ResourceSpec(
                cluster_mode=revision.cluster_config.mode,
                cluster_size=revision.cluster_config.size,
                resource_slots={
                    e.resource_type: e.quantity
                    for e in revision.resource_config.resource_slots.entries
                },
                resource_opts={
                    e.name: e.value for e in revision.resource_config.resource_opts.entries
                }
                if revision.resource_config.resource_opts
                else None,
            ),
            mounts=VFolderMountsCreator(
                model_vfolder_id=mount_config.vfolder_id,
                model_definition_path=mount_config.definition_path,
                model_mount_destination=mount_config.mount_destination,
                extra_mounts=[
                    MountInfo(
                        vfolder_id=m.vfolder_id,
                        mount_destination=m.mount_destination,
                        mount_perm=m.mount_perm,
                        subpath=m.subpath,
                    )
                    for m in (revision.extra_mounts or [])
                ],
                model_mount_perm=mount_config.mount_perm,
                vfolder_subpath=mount_config.subpath,
            ),
            model_definition=revision.model_definition.to_draft()
            if revision.model_definition is not None
            else None,
            revision_preset_id=revision.revision_preset_id,
            execution=ExecutionSpec(
                runtime_variant_id=revision.model_runtime_config.runtime_variant_id,
                environ={e.name: e.value for e in revision.model_runtime_config.environ.entries}
                if revision.model_runtime_config.environ
                else None,
            ),
            runtime_variant_preset_values=[
                RuntimeVariantPresetValueData(
                    preset_id=RuntimeVariantPresetID(preset_input.preset_id),
                    value=preset_input.value,
                )
                for preset_input in (
                    revision.model_runtime_config.runtime_variant_preset_values or []
                )
            ],
        )

    @staticmethod
    def _size(value: int | None) -> BinarySizeInfo | None:
        return None if value is None else BinarySize.to_size_info(value)

    @staticmethod
    def _reason(reason: EstimateReason) -> EstimateReasonInfo:
        return EstimateReasonInfo(
            code=reason.code,
            values=[
                EstimateReasonValueInfo(key=key, value=value)
                for key, value in reason.values.items()
            ],
        )

    @classmethod
    def _to_node(cls, estimate: MemoryEstimate) -> DeploymentMemoryEstimateNode:
        engine = estimate.engine
        required = estimate.required
        assigned = estimate.assigned
        return DeploymentMemoryEstimateNode(
            engine_settings=EngineSettingsInfo(
                model_path=engine.model_path,
                gpu_memory_utilization=engine.gpu_memory_utilization,
                tensor_parallel=engine.tensor_parallel,
                pipeline_parallel=engine.pipeline_parallel,
                data_parallel=engine.data_parallel,
                max_length=engine.max_length,
                dtype=engine.dtype,
                kv_cache_dtype=engine.kv_cache_dtype,
                quantization=engine.quantization,
            ),
            required=RequiredMemoryInfo(
                weights_bytes=cls._size(required.weights_bytes),
                kv_cache_bytes=cls._size(required.kv_cache_bytes),
                total_bytes=cls._size(required.total_bytes),
                per_gpu_bytes=cls._size(required.per_gpu_bytes),
            ),
            gpu_count=GpuCountInfo(
                requested=assigned.requested_gpu_count,
                engine=engine.engine_gpu_count,
            ),
            assigned=AssignedMemoryInfo(
                per_gpu_min_bytes=cls._size(assigned.per_gpu_min_bytes),
                per_gpu_max_bytes=cls._size(assigned.per_gpu_max_bytes),
                usable_per_gpu_bytes=cls._size(estimate.usable_per_gpu_bytes),
            ),
            verdict=estimate.verdict,
            reasons=[cls._reason(r) for r in estimate.reasons],
        )
