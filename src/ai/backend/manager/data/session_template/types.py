from __future__ import annotations

from dataclasses import dataclass

from ai.backend.common.data.user.types import UserRole
from ai.backend.common.identifier.domain import DomainName


@dataclass(frozen=True)
class SessionTemplateOwnerData:
    """What the check of a user and a project named as a template's owner reads."""

    role: UserRole
    domain_name: DomainName
    is_domain_active: bool
    project_domain: DomainName | None
    is_project_member: bool
