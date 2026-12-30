from __future__ import annotations

from collections.abc import Collection, Sequence
from dataclasses import dataclass, field
from datetime import datetime
from typing import Any, override

import sqlalchemy as sa
from sqlalchemy.dialects.postgresql import JSONB
from sqlalchemy.orm import InstrumentedAttribute

from ai.backend.common.data.entity.session import SessionID
from ai.backend.common.data.filter_specs import UUIDInMatchSpec
from ai.backend.common.types import SessionId
from ai.backend.manager.data.session.types import SessionEntityData, SessionStatus
from ai.backend.manager.models.clauses import QueryCondition
from ai.backend.manager.models.session.row import SessionRow
from ai.backend.manager.models.session.searchable_fields import SessionSearchableFields
from ai.backend.manager.models.specs.types import IntegrityErrorCheck
from ai.backend.manager.models.specs.updater import DataBatchUpdater, DataUpdater
from ai.backend.manager.models.utils import sql_json_merge
from ai.backend.manager.types import OptionalState, TriState


def options_without_cluster_ssh() -> sa.ColumnElement[Any]:
    """The ``sessions.options`` value with the cluster SSH setup, private key included, deleted."""
    return sa.type_coerce(SessionRow.__table__.c.options, JSONB).op("-")(
        sa.literal("cluster_ssh", sa.Text)
    )


@dataclass
class SessionUpdater(DataUpdater[SessionRow, SessionEntityData]):
    """Rename a session, re-rank it or replace its tag.

    A rename also names every kernel of the session, which the caller carries out
    beside this update.
    """

    session_id: SessionID
    name: OptionalState[str] = field(default_factory=OptionalState[str].nop)
    priority: OptionalState[int] = field(default_factory=OptionalState[int].nop)
    tag: TriState[str] = field(default_factory=TriState[str].nop)

    @property
    @override
    def row_class(self) -> type[SessionRow]:
        return SessionRow

    @override
    def target_id_column(self) -> InstrumentedAttribute[Any]:
        return SessionRow.id

    @override
    def target_id_value(self) -> SessionID:
        return self.session_id

    @property
    @override
    def integrity_error_checks(self) -> Sequence[IntegrityErrorCheck]:
        return ()

    @override
    def build_values(self) -> dict[str, Any]:
        to_update: dict[str, Any] = {}
        self.name.update_dict(to_update, "name")
        self.priority.update_dict(to_update, "priority")
        self.tag.update_dict(to_update, "tag")
        return to_update

    @override
    def to_data(self, row: SessionRow) -> SessionEntityData:
        return SessionSearchableFields.own.to_data(row)


@dataclass
class SessionStatusBatchUpdater(DataBatchUpdater[SessionRow, SessionEntityData]):
    """Move the named sessions to one status, stamping when it happened.

    ``except_statuses`` leaves the sessions already in one of them alone, so a caller
    that must not disturb, say, a terminal session says which those are.
    ``from_statuses`` moves only the sessions still in one of them, the statuses they
    were read in, to ``to_status``.
    """

    session_ids: Sequence[SessionId]
    to_status: SessionStatus
    status_changed_at: datetime
    reason: str | None = None
    except_statuses: Collection[SessionStatus] = ()
    from_statuses: Collection[SessionStatus] = ()

    @property
    @override
    def row_class(self) -> type[SessionRow]:
        return SessionRow

    @override
    def conditions(self) -> list[QueryCondition]:
        fields = SessionSearchableFields.own
        conditions = [fields.id.filter.in_(UUIDInMatchSpec(values=self.session_ids, negated=False))]
        if self.except_statuses:
            conditions.append(fields.status.filter.not_in(self.except_statuses))
        if self.from_statuses:
            conditions.append(fields.status.filter.in_(self.from_statuses))
        return conditions

    @property
    @override
    def integrity_error_checks(self) -> Sequence[IntegrityErrorCheck]:
        return ()

    @override
    def build_values(self) -> dict[str, Any]:
        values: dict[str, Any] = {
            "status": self.to_status,
            "status_history": sql_json_merge(
                SessionRow.__table__.c.status_history,
                (),
                {self.to_status.name: self.status_changed_at.isoformat()},
            ),
        }
        if self.reason is not None:
            values["status_info"] = self.reason

        if self.to_status == SessionStatus.RUNNING:
            values["starts_at"] = self.status_changed_at
            values["status_info"] = None
        elif self.to_status == SessionStatus.TERMINATED:
            values["terminated_at"] = self.status_changed_at
        elif self.to_status == SessionStatus.PENDING:
            # Queued afresh: the previous run's start time must not survive.
            values["starts_at"] = None

        # A requeued session gets a new cluster SSH setup, and the private key of a started or
        # ended one has no further use.
        if (
            self.to_status in (SessionStatus.PENDING, SessionStatus.RUNNING)
            or self.to_status in SessionStatus.terminal_statuses()
        ):
            values["options"] = options_without_cluster_ssh()

        return values

    @override
    def to_data(self, row: SessionRow) -> SessionEntityData:
        return SessionSearchableFields.own.to_data(row)
