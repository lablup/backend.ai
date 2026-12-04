from dataclasses import dataclass
from typing import override

from ai.backend.common.data.entity.domain import DomainName
from ai.backend.common.data.entity.project import ProjectEntityType, ProjectID
from ai.backend.common.data.entity.types import EntityType
from ai.backend.manager.actions.types import ActionOperationType
from ai.backend.manager.actions.v2.global_scope.base import BaseGlobalAction


@dataclass(frozen=True)
class PublicGetProjectDomainAction(BaseGlobalAction):
    """Read the name of the domain a project belongs to."""

    project_id: ProjectID

    @override
    @classmethod
    def entity_type(cls) -> EntityType:
        return ProjectEntityType()

    @override
    @classmethod
    def operation_type(cls) -> ActionOperationType:
        return ActionOperationType.GET

    @override
    @classmethod
    def action_name(cls) -> str:
        return "public_get_project_domain"


@dataclass(frozen=True)
class PublicGetProjectDomainActionResult:
    domain_name: DomainName
