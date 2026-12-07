from __future__ import annotations

from dataclasses import dataclass

from ai.backend.common.data.entity.domain import DomainID, DomainName
from ai.backend.common.data.entity.project import ProjectID


@dataclass(frozen=True)
class ProjectAccess:
    """An active project a user may act in, and the domain whose rules apply there."""

    project_id: ProjectID
    domain_id: DomainID
    domain_name: DomainName
