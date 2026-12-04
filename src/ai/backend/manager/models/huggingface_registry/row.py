from __future__ import annotations

import logging
import uuid
from typing import TYPE_CHECKING, override

import sqlalchemy as sa
from sqlalchemy.orm import Mapped, foreign, mapped_column, relationship

from ai.backend.logging.structured import StructuredLogger
from ai.backend.manager.models.base import (
    GUID,
    Base,
)

if TYPE_CHECKING:
    from ai.backend.manager.models.artifact_registries.row import ArtifactRegistryRow

log = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]

__all__ = ("HuggingFaceRegistryRow",)


def _get_registry_meta_join_condition() -> sa.ColumnElement[bool]:
    from ai.backend.manager.models.artifact_registries.row import ArtifactRegistryRow

    return HuggingFaceRegistryRow.id == foreign(ArtifactRegistryRow.registry_id)


class HuggingFaceRegistryRow(Base):
    __tablename__ = "huggingface_registries"

    id: Mapped[uuid.UUID] = mapped_column(
        "id", GUID, primary_key=True, server_default=sa.text("uuid_generate_v7()")
    )
    url: Mapped[str] = mapped_column("url", sa.String, nullable=False)
    token: Mapped[str | None] = mapped_column("token", sa.String, nullable=True, default=None)

    meta: Mapped[ArtifactRegistryRow | None] = relationship(
        "ArtifactRegistryRow",
        back_populates="huggingface_registries",
        primaryjoin=_get_registry_meta_join_condition,
        uselist=False,
        viewonly=True,
    )

    @override
    def __str__(self) -> str:
        return f"HuggingFaceRegistryRow(id={self.id}, url={self.url}, token={self.token})"

    @override
    def __repr__(self) -> str:
        return self.__str__()
