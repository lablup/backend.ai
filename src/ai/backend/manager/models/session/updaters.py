from __future__ import annotations

from collections.abc import Collection, Sequence
from dataclasses import dataclass, field
from datetime import datetime
from typing import Any, Final, override

import sqlalchemy as sa
from sqlalchemy.orm import InstrumentedAttribute

from ai.backend.common.data.entity.session import SessionID
from ai.backend.common.data.filter_specs import UUIDInMatchSpec
from ai.backend.common.types import SessionId
from ai.backend.manager.data.kernel.types import KernelStatus
from ai.backend.manager.data.session.types import SessionEntityData, SessionStatus
from ai.backend.manager.models.clauses import QueryCondition
from ai.backend.manager.models.session.row import SessionRow, options_without_cluster_ssh
from ai.backend.manager.models.session.searchable_fields import SessionSearchableFields
from ai.backend.manager.models.specs.types import IntegrityErrorCheck
from ai.backend.manager.models.specs.updater import DataBatchUpdater, DataUpdater
from ai.backend.manager.models.utils import sql_json_merge
from ai.backend.manager.types import OptionalState, TriState

# A timestamp with an offset that PostgreSQL can cast without an error,
# calendar limits such as February 29 included.
_TIMESTAMPTZ_PATTERN: Final[str] = (
    r"^([1-9]\d{3}-((0[13578]|1[02])-(0[1-9]|[12]\d|3[01])"
    r"|(0[469]|11)-(0[1-9]|[12]\d|30)"
    r"|02-(0[1-9]|1\d|2[0-8]))"
    r"|([1-9]\d(0[48]|[2468][048]|[13579][26])|([2468][048]|[13579][26])00)-02-29)"
    r"T([01]\d|2[0-3]):[0-5]\d:[0-5]\d(\.\d{1,6})?"
    r"[+-](0\d|1[0-4]):[0-5]\d$"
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


@dataclass(kw_only=True)
class StalledCreatingSessionBatchUpdater(SessionStatusBatchUpdater):
    """Move the named sessions that have stayed in CREATING since before ``entered_before``
    and still hold a kernel that is not running."""

    entered_before: datetime

    @override
    def conditions(self) -> list[QueryCondition]:
        kernels = SessionSearchableFields.nested.kernels
        not_running = kernels.fields.status.filter.in_(KernelStatus.pre_running_statuses())
        entered_before = self.entered_before

        def entered_creating_before() -> sa.sql.expression.ColumnElement[bool]:
            entered_at = SessionRow.status_history[SessionStatus.CREATING.name].astext
            # CASE keeps the cast off an unreadable value, which would fail the whole
            # statement; such a row yields NULL and is left out.
            entered_at_time = sa.case(
                (
                    entered_at.regexp_match(_TIMESTAMPTZ_PATTERN),
                    sa.cast(entered_at, sa.DateTime(timezone=True)),
                ),
                else_=sa.null(),
            )
            return entered_at_time < entered_before

        return [
            *super().conditions(),
            SessionSearchableFields.own.status.filter.in_([SessionStatus.CREATING]),
            entered_creating_before,
            kernels.correlation.some([not_running]),
        ]
