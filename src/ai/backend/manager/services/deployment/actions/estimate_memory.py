"""Action for estimating the memory of a deployment before it is created."""

from collections.abc import Sequence
from dataclasses import dataclass
from typing import override
from uuid import UUID

from ai.backend.common.data.entity.agent import AgentUUID
from ai.backend.common.data.entity.project import ProjectID
from ai.backend.common.data.entity.types import EntityIdentifier
from ai.backend.common.data.model_deployment.memory_estimate import MemoryEstimate
from ai.backend.manager.actions.types import ActionOperationType
from ai.backend.manager.data.deployment.creator import ModelRevisionCreator
from ai.backend.manager.services.deployment.actions.base import (
    DeploymentScopeAction,
    DeploymentScopeActionResult,
)


@dataclass
class EstimateDeploymentMemoryAction(DeploymentScopeAction):
    """Estimate the memory of a deployment revision. Gated like deployment creation."""

    project_id: ProjectID
    requester_id: UUID
    resource_group_name: str
    designated_agents: frozenset[AgentUUID]
    revision: ModelRevisionCreator

    @override
    def scope_targets(self) -> Sequence[EntityIdentifier]:
        return (self.project_id,)

    @override
    @classmethod
    def action_name(cls) -> str:
        return "estimate_deployment_memory"

    @override
    @classmethod
    def operation_type(cls) -> ActionOperationType:
        return ActionOperationType.CREATE


@dataclass
class EstimateDeploymentMemoryActionResult(DeploymentScopeActionResult):
    estimate: MemoryEstimate
