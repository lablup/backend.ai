"""DataQuerier implementations for session templates."""

from __future__ import annotations

from dataclasses import dataclass
from typing import Any, override

from sqlalchemy.orm import InstrumentedAttribute

from ai.backend.common.data.entity.session_template import SessionTemplateID
from ai.backend.manager.data.session_template.types import SessionTemplateOwner
from ai.backend.manager.models.session_template.row import SessionTemplateRow
from ai.backend.manager.models.specs.querier import DataQuerier

__all__ = ("SessionTemplateOwnerQuerier",)


@dataclass
class SessionTemplateOwnerQuerier(DataQuerier[SessionTemplateRow, SessionTemplateOwner]):
    """Reads the user and the project one session template belongs to."""

    template_id: SessionTemplateID

    @override
    def row_class(self) -> type[SessionTemplateRow]:
        return SessionTemplateRow

    @override
    def entity_id_column(self) -> InstrumentedAttribute[Any]:
        return SessionTemplateRow.id

    @override
    def entity_id_value(self) -> SessionTemplateID:
        return self.template_id

    @override
    def to_data(self, row: SessionTemplateRow) -> SessionTemplateOwner:
        return SessionTemplateOwner(user_id=row.user_uuid, project_id=row.group_id)
