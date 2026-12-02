"""Estimate the memory a deployment revision needs against what its replica gets."""

from __future__ import annotations

import functools
from collections.abc import Sequence
from uuid import UUID

from ai.backend.common.data.model_deployment.memory_estimate import (
    EstimateReason,
    MemoryEstimate,
)
from ai.backend.manager.data.deployment.creator import ModelRevisionCreator
from ai.backend.manager.data.deployment.types import RevisionDraft
from ai.backend.manager.errors.api import InvalidAPIParameters
from ai.backend.manager.repositories.deployment.repository import DeploymentRepository
from ai.backend.manager.repositories.runtime_variant_preset.repository import (
    RuntimeVariantPresetRepository,
)
from ai.backend.manager.services.deployment.memory_estimate.assigned import (
    NotComputedAssignedMemoryCalculator,
)
from ai.backend.manager.services.deployment.memory_estimate.calculator import (
    AssignedMemoryCalculator,
    AssignedMemoryQuery,
    RequiredMemoryCalculator,
    RequiredMemoryQuery,
)
from ai.backend.manager.services.deployment.memory_estimate.engine_settings import (
    resolve_engine_settings,
)
from ai.backend.manager.services.deployment.memory_estimate.required import (
    NotComputedRequiredMemoryCalculator,
)
from ai.backend.manager.services.deployment.memory_estimate.verdict import decide_verdict
from ai.backend.manager.sokovan.deployment.revision_draft.reader import RevisionDraftReader

__all__ = ("DeploymentMemoryEstimator",)


class DeploymentMemoryEstimator:
    _deployment_repository: DeploymentRepository
    _runtime_variant_preset_repository: RuntimeVariantPresetRepository
    _draft_reader: RevisionDraftReader
    _required_calculator: RequiredMemoryCalculator
    _assigned_calculator: AssignedMemoryCalculator

    def __init__(
        self,
        deployment_repository: DeploymentRepository,
        runtime_variant_preset_repository: RuntimeVariantPresetRepository,
        required_calculator: RequiredMemoryCalculator | None = None,
        assigned_calculator: AssignedMemoryCalculator | None = None,
        draft_reader: RevisionDraftReader | None = None,
    ) -> None:
        self._deployment_repository = deployment_repository
        self._runtime_variant_preset_repository = runtime_variant_preset_repository
        self._draft_reader = draft_reader or RevisionDraftReader(deployment_repository)
        self._required_calculator = required_calculator or NotComputedRequiredMemoryCalculator()
        self._assigned_calculator = assigned_calculator or NotComputedAssignedMemoryCalculator()

    async def estimate(
        self,
        *,
        requester_id: UUID,
        resource_group_name: str,
        designated_agent_ids: Sequence[UUID],
        revision: ModelRevisionCreator,
    ) -> MemoryEstimate:
        # The vfolder checks of deployment creation: unreadable is VFolderNotFound,
        # unmountable is VFolderPermissionError.
        await self._deployment_repository.resolve_user_vfolder_permissions(
            requester_id,
            [
                revision.mounts.model_vfolder_id,
                *(m.vfolder_id for m in revision.mounts.extra_mounts),
            ],
        )
        runtime_variant_id = revision.execution.runtime_variant_id if revision.execution else None
        if runtime_variant_id is None:
            raise InvalidAPIParameters("runtime_variant_id is required to estimate the memory.")

        drafts = await self._draft_reader.read_for_deployment_revision(
            runtime_variant_id=runtime_variant_id,
            request_draft=revision.to_draft_with_extra_mount([], revision.mounts.model_mount_perm),
            preset_id=revision.revision_preset_id,
        )
        merged = functools.reduce(RevisionDraft.merge, drafts, RevisionDraft())
        presets = await self._runtime_variant_preset_repository.get_by_runtime_variant(
            runtime_variant_id
        )
        engine = resolve_engine_settings(presets, merged.runtime_variant_preset_values)
        resource_slots = {name: str(value) for name, value in (merged.resource_slots or {}).items()}

        required = await self._required_calculator.calculate(
            RequiredMemoryQuery(
                model_vfolder_id=revision.mounts.model_vfolder_id,
                model_vfolder_subpath=revision.mounts.vfolder_subpath,
                engine=engine,
                model_mount_destination=revision.mounts.model_mount_destination,
            )
        )
        assigned = await self._assigned_calculator.calculate(
            AssignedMemoryQuery(
                resource_group_name=resource_group_name,
                designated_agent_ids=designated_agent_ids,
                resource_slots=resource_slots,
                engine=engine,
            )
        )
        verdict = decide_verdict(required.memory, assigned.memory, engine)
        reasons: list[EstimateReason] = [*required.reasons, *assigned.reasons, *verdict.reasons]
        return MemoryEstimate(
            engine=engine,
            required=required.memory,
            assigned=assigned.memory,
            usable_per_gpu_bytes=verdict.usable_per_gpu_bytes,
            verdict=verdict.verdict,
            reasons=tuple(reasons),
        )
