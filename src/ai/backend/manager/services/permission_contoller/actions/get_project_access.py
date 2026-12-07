from __future__ import annotations

from dataclasses import dataclass
from typing import override

from ai.backend.common.data.entity.project import ProjectEntityType
from ai.backend.common.data.entity.types import EntityType
from ai.backend.manager.actions.types import ActionOperationType
from ai.backend.manager.actions.v2.global_scope.base import BaseGlobalAction
from ai.backend.manager.data.permission.project_access import ProjectAccess, ProjectAccessRequest


@dataclass(frozen=True)
class PublicGetProjectAccessAction(BaseGlobalAction):
    """The domain a user works in when acting on an entity type in a project.

    The request names what the user is about to do; the answer is a refusal when the
    user may not.
    """

    request: ProjectAccessRequest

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
        return "public_get_project_access"


@dataclass(frozen=True)
class PublicGetProjectAccessActionResult:
    access: ProjectAccess
