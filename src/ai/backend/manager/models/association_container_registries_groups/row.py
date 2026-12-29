from __future__ import annotations

import logging
from collections.abc import Sequence

import sqlalchemy as sa
from sqlalchemy.orm import Mapped, mapped_column

from ai.backend.common.data.entity.container_registry import (
    AssociationContainerRegistriesGroupsID,
    ContainerRegistryID,
)
from ai.backend.common.data.entity.project import ProjectID
from ai.backend.logging.structured import StructuredLogger
from ai.backend.manager.models.base import GUID, Base

log = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]

__all__: Sequence[str] = ("AssociationContainerRegistriesGroupsRow",)


class AssociationContainerRegistriesGroupsRow(Base):
    __tablename__ = "association_container_registries_groups"
    __table_args__ = (
        sa.Index(
            "uq_project_default_registry",
            "project_id",
            unique=True,
            postgresql_where=sa.text("is_default"),
        ),
        sa.UniqueConstraint("registry_id", "project_id", name="uq_registry_id_project_id"),
    )

    id: Mapped[AssociationContainerRegistriesGroupsID] = mapped_column(
        "id",
        GUID(AssociationContainerRegistriesGroupsID),
        primary_key=True,
        server_default=sa.text("uuid_generate_v7()"),
    )
    registry_id: Mapped[ContainerRegistryID] = mapped_column(
        "registry_id",
        GUID(ContainerRegistryID),
        # Named explicitly: the naming convention would generate a 75-character name,
        # over PostgreSQL's 63-character limit.
        sa.ForeignKey(
            "container_registries.id",
            ondelete="CASCADE",
            name="fk_association_container_registries_groups_registry_id",
        ),
        nullable=False,
    )
    project_id: Mapped[ProjectID] = mapped_column(
        "project_id",
        GUID(ProjectID),
        sa.ForeignKey(
            "groups.id",
            ondelete="CASCADE",
            name="fk_association_container_registries_groups_project_id",
        ),
        nullable=False,
    )

    is_default: Mapped[bool] = mapped_column(
        sa.Boolean, nullable=False, default=False, server_default=sa.false()
    )
