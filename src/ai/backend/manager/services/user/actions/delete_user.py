from __future__ import annotations

from dataclasses import dataclass
from typing import override
from uuid import UUID

from ai.backend.common.data.entity.types import EntityIdentifier, EntityType
from ai.backend.common.data.entity.user import UserEntityType, UserID
from ai.backend.manager.actions.types import ActionOperationType
from ai.backend.manager.actions.v2.global_scope.base import BaseGlobalAction
from ai.backend.manager.actions.v2.single_entity.base import BaseSingleEntityAction

__all__ = (
    "DeleteUserAction",
    "DeleteUserActionResult",
    "BulkDeleteUserAction",
    "BulkDeleteUserActionResult",
)


@dataclass(frozen=True)
class DeleteUserAction(BaseSingleEntityAction):
    """Retire one user."""

    user_id: UserID

    @override
    def entity_id(self) -> EntityIdentifier:
        return self.user_id

    @override
    @classmethod
    def operation_type(cls) -> ActionOperationType:
        return ActionOperationType.DELETE

    @override
    @classmethod
    def action_name(cls) -> str:
        return "delete_user"


@dataclass(frozen=True)
class DeleteUserActionResult:
<<<<<<< HEAD
    pass
=======
    user: UserData


@dataclass(frozen=True)
class BulkDeleteUserAction(BaseGlobalAction):
    """Retire several users at once, all or none."""

    user_ids: list[UUID]

    @override
    @classmethod
    def entity_type(cls) -> EntityType:
        return UserEntityType()

    @override
    @classmethod
    def operation_type(cls) -> ActionOperationType:
        return ActionOperationType.DELETE

    @override
    @classmethod
    def action_name(cls) -> str:
        return "global_delete_users"


@dataclass(frozen=True)
class BulkDeleteUserActionResult:
    users: list[UserData]
>>>>>>> fe5e4635 (fix(BAI-1530): make bulk user delete atomic, check self allowed IP lockout, fill bulk purge successes (#17425))
