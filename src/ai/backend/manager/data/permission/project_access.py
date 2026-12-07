from __future__ import annotations

from dataclasses import dataclass

from ai.backend.common.data.entity.domain import DomainID, DomainName
from ai.backend.common.data.entity.project import ProjectID
from ai.backend.common.data.entity.types import EntityType
from ai.backend.common.data.entity.user import UserID
from ai.backend.common.data.permission.types import Permission
from ai.backend.common.data.user.types import UserRole


@dataclass(frozen=True)
class ProjectAccessRequest:
    """A user about to act in a project: which entity type, and which permission on it."""

    user_id: UserID
    user_role: UserRole
    project_id: ProjectID
    entity_type: EntityType
    permission: Permission


@dataclass(frozen=True)
class ProjectAccess:
    """An active project a user may act in, and the domain whose rules apply there."""

    project_id: ProjectID
    domain_id: DomainID
    domain_name: DomainName
