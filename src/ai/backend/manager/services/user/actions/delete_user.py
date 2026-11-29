from dataclasses import dataclass
from typing import override
from uuid import UUID

<<<<<<< HEAD
from ai.backend.common.data.permission.types import RBACElementType
from ai.backend.manager.actions.action import BaseActionResult
from ai.backend.manager.actions.types import ActionOperationType
from ai.backend.manager.data.permission.types import RBACElementRef
from ai.backend.manager.services.user.actions.base import (
    UserAction,
    UserSingleEntityAction,
    UserSingleEntityActionResult,
=======
from ai.backend.common.data.entity.types import EntityIdentifier, EntityType
from ai.backend.common.data.entity.user import UserEntityType, UserID
from ai.backend.manager.actions.types import ActionOperationType
from ai.backend.manager.actions.v2.global_scope.base import BaseGlobalAction
from ai.backend.manager.actions.v2.single_entity.base import BaseSingleEntityAction
from ai.backend.manager.data.user.types import UserData

__all__ = (
    "DeleteUserAction",
    "DeleteUserActionResult",
    "BulkDeleteUserAction",
    "BulkDeleteUserActionResult",
>>>>>>> fe5e46352 (fix(BAI-1530): make bulk user delete atomic, check self allowed IP lockout, fill bulk purge successes (#17425))
)


@dataclass
class DeleteUserAction(UserAction):
    email: str

    @override
    def entity_id(self) -> str | None:
        return None

    @override
    @classmethod
    def operation_type(cls) -> ActionOperationType:
        return ActionOperationType.DELETE


@dataclass
class DeleteUserActionResult(BaseActionResult):
    @override
    def entity_id(self) -> str | None:
        return None


@dataclass
class DeleteUserByIdAction(UserSingleEntityAction):
    """UUID-based user soft-delete action for Strawberry v2 mutations."""

    user_id: UUID

    @override
    def entity_id(self) -> str | None:
        return str(self.user_id)

    @override
    @classmethod
    def operation_type(cls) -> ActionOperationType:
        return ActionOperationType.DELETE

    @override
    def target_entity_id(self) -> str:
        return str(self.user_id)

    @override
    def target_element(self) -> RBACElementRef:
        return RBACElementRef(RBACElementType.USER, str(self.user_id))


<<<<<<< HEAD
@dataclass
class DeleteUserByIdActionResult(UserSingleEntityActionResult):
    @override
    def entity_id(self) -> str | None:
        return None

    @override
    def target_entity_id(self) -> str:
        return ""
=======
@dataclass(frozen=True)
class DeleteUserActionResult:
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
>>>>>>> fe5e46352 (fix(BAI-1530): make bulk user delete atomic, check self allowed IP lockout, fill bulk purge successes (#17425))
