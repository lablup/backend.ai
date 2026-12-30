"""Query conditions for reconcile history rows."""

from __future__ import annotations

import sqlalchemy as sa

from ai.backend.manager.data.session.types import KERNEL_CREATION_IN_PROGRESS_HISTORY_CODE
from ai.backend.manager.models.clauses import QueryCondition
from ai.backend.manager.models.mixins.history import ReconcileHistoryMixin

__all__ = ("ReconcileHistoryConditions",)


class ReconcileHistoryConditions:
    @staticmethod
    def counted(history_class: type[ReconcileHistoryMixin]) -> QueryCondition:
        """Rows the attempt count is read from and a counted repeat merges onto."""

        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return history_class.error_code.is_distinct_from(
                KERNEL_CREATION_IN_PROGRESS_HISTORY_CODE
            )

        return inner
