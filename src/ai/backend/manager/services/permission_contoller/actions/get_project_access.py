from __future__ import annotations

from dataclasses import dataclass
from typing import override

from ai.backend.common.data.entity.project import ProjectEntityType, ProjectID
from ai.backend.common.data.entity.types import EntityType
from ai.backend.common.data.entity.user import UserID
from ai.backend.common.data.permission.types import Permission
from ai.backend.common.data.user.types import UserRole
from ai.backend.manager.actions.types import ActionOperationType
from ai.backend.manager.actions.v2.global_scope.base import BaseGlobalAction
from ai.backend.manager.data.permission.project_access import ProjectAccess


@dataclass(frozen=True)
class PublicGetProjectAccessAction(BaseGlobalAction):
    """The domain a user works in when acting on an entity type in a project.

    The caller names what it is about to do (``required_entity_type`` and
    ``required_permission``); the answer is a refusal when the user may not.
    """

    user_id: UserID
    user_role: UserRole
    project_id: ProjectID
    required_entity_type: EntityType
    required_permission: Permission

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
