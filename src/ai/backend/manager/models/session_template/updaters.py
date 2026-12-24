"""DataUpdater implementations for session templates."""

from __future__ import annotations

from collections.abc import Mapping, Sequence
from dataclasses import dataclass
from typing import Any, override

from sqlalchemy.orm import InstrumentedAttribute

from ai.backend.common.data.entity.session_template import SessionTemplateID
from ai.backend.manager.data.session_template.types import SessionTemplateOwner
from ai.backend.manager.models.session_template.row import SessionTemplateRow
from ai.backend.manager.models.specs.types import IntegrityErrorCheck
from ai.backend.manager.models.specs.updater import DataUpdater

__all__ = ("SessionTemplateUpdater",)


@dataclass
class SessionTemplateUpdater(DataUpdater[SessionTemplateRow, SessionTemplateID]):
    """Updates one session template and its owner. The caller transfers it between the
    owning scopes in the same transaction."""

    template_id: SessionTemplateID
    owner: SessionTemplateOwner
    name: str
    template: Mapping[str, Any]

    @property
    @override
    def row_class(self) -> type[SessionTemplateRow]:
        return SessionTemplateRow

    @override
    def target_id_column(self) -> InstrumentedAttribute[Any]:
        return SessionTemplateRow.id

    @override
    def target_id_value(self) -> SessionTemplateID:
        return self.template_id

    @property
    @override
    def integrity_error_checks(self) -> Sequence[IntegrityErrorCheck]:
        return ()

    @override
    def build_values(self) -> dict[str, Any]:
        return {
            "user_uuid": self.owner.user_id,
            "group_id": self.owner.project_id,
            "name": self.name,
            "template": dict(self.template),
        }

    @override
    def to_data(self, row: SessionTemplateRow) -> SessionTemplateID:
        return row.id
