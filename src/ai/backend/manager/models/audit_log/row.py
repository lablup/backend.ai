from __future__ import annotations

import logging
import uuid
from datetime import datetime, timedelta
from typing import override

import sqlalchemy as sa
from sqlalchemy.orm import Mapped, mapped_column

from ai.backend.common.data.entity.audit_log import AuditLogID
from ai.backend.common.data.entity.types import EntityType
from ai.backend.common.data.entity.user import UserID
from ai.backend.logging.structured import StructuredLogger
from ai.backend.manager.actions.spec import ActionKind
from ai.backend.manager.actions.types import OperationStatus
from ai.backend.manager.models.base import (
    GUID,
    Base,
    EntityTypeColumn,
    IPAddressColumn,
    StrEnumType,
)

log = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]

__all__ = ("AuditLogRow",)


class AuditLogRow(Base):
    """One audit record. ``action_kind`` says which shape wrote it; the target columns
    carry what that shape has. NULL ``action_kind`` means the row predates the column.
    """

    __tablename__ = "audit_logs"
    __table_args__ = (sa.Index("ix_audit_logs_lookup", "lookup_kind", "lookup_key"),)

    id: Mapped[AuditLogID] = mapped_column(
        "id", GUID(AuditLogID), primary_key=True, server_default=sa.text("uuid_generate_v7()")
    )

    action_kind: Mapped[ActionKind | None] = mapped_column(
        "action_kind", StrEnumType(ActionKind), nullable=True
    )

    # NULL for a relation operation: it names two scopes and no entity kind.
    entity_type: Mapped[EntityType | None] = mapped_column(
        "entity_type", EntityTypeColumn(), index=True, nullable=True
    )
    operation: Mapped[str] = mapped_column("operation", sa.String, index=True, nullable=False)

    # Declared by v2 actions; legacy rows carry the "entity_type:operation" spec type.
    action_name: Mapped[str] = mapped_column("action_name", sa.String, index=True, nullable=False)

    entity_id: Mapped[uuid.UUID | None] = mapped_column(
        "entity_id",
        GUID(),
        nullable=True,
        index=True,
    )

    # Plain indexed columns, not JSON: a lookup's key is the only thing identifying its
    # row, so it has to be filterable with the same string conditions as everything else.
    lookup_kind: Mapped[str | None] = mapped_column("lookup_kind", sa.String, nullable=True)
    lookup_key: Mapped[str | None] = mapped_column("lookup_key", sa.String, nullable=True)

    created_at: Mapped[datetime] = mapped_column(
        "created_at",
        sa.DateTime(timezone=True),
        server_default=sa.func.now(),
        nullable=False,
        index=True,
    )

    action_id: Mapped[uuid.UUID] = mapped_column("action_id", GUID, nullable=False)
    request_id: Mapped[str | None] = mapped_column("request_id", sa.String, nullable=True)
    triggered_by: Mapped[str | None] = mapped_column("triggered_by", sa.String, nullable=True)
    acted_as: Mapped[UserID | None] = mapped_column("acted_as", GUID(UserID), nullable=True)
    description: Mapped[str] = mapped_column("description", sa.String, nullable=False)
    duration: Mapped[timedelta | None] = mapped_column("duration", sa.Interval, nullable=True)
    # The address of the request that produced this record, masked per the client IP
    # masking policy. NULL when the policy records none, or the address was unusable.
    client_ip: Mapped[str | None] = mapped_column("client_ip", IPAddressColumn, nullable=True)

    status: Mapped[OperationStatus] = mapped_column(
        "status",
        StrEnumType(OperationStatus),
        nullable=False,
    )

    @override
    def __str__(self) -> str:
        return (
            f"AuditLogRow("
            f"entity_type: {self.entity_type}, "
            f"operation: {self.operation}, "
            f"created_at: {self.created_at}, "
            f"action_kind: {self.action_kind}, "
            f"action_name: {self.action_name}, "
            f"entity_id: {self.entity_id}, "
            f"lookup_kind: {self.lookup_kind}, "
            f"lookup_key: {self.lookup_key}, "
            f"action_id: {self.action_id}, "
            f"request_id: {self.request_id}, "
            f"triggered_by: {self.triggered_by}, "
            f"acted_as: {self.acted_as}, "
            f"description: {self.description}, "
            f"duration: {self.duration}, "
            f"status: {self.status.value}"
            f")"
        )

    @override
    def __repr__(self) -> str:
        return self.__str__()
