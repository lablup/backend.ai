from __future__ import annotations

from collections.abc import Callable
from datetime import UTC, datetime

import pytest
import sqlalchemy as sa

from ai.backend.common.dto.manager.query import DateTimeFilter, NullableDateTimeFilter

_DT = datetime(2024, 1, 1, tzinfo=UTC)
_column: sa.ColumnClause[datetime] = sa.column("created_at", sa.DateTime(timezone=True))


def _before(dt: datetime) -> Callable[[], sa.ColumnElement[bool]]:
    return lambda: _column <= dt


def _after(dt: datetime) -> Callable[[], sa.ColumnElement[bool]]:
    return lambda: _column >= dt


def _equals(dt: datetime) -> Callable[[], sa.ColumnElement[bool]]:
    return lambda: _column == dt


class TestBuildQueryConditions:
    @pytest.mark.parametrize("filter_type", [DateTimeFilter, NullableDateTimeFilter])
    @pytest.mark.parametrize(
        ("field", "expected_sql"),
        [
            ("equals", "created_at = :created_at_1"),
            ("not_equals", "created_at != :created_at_1"),
            ("before", "created_at <= :created_at_1"),
            ("after", "created_at >= :created_at_1"),
        ],
    )
    def test_build_query_conditions(
        self, filter_type: type[DateTimeFilter], field: str, expected_sql: str
    ) -> None:
        dt_filter = filter_type.model_validate({field: _DT})

        conditions = dt_filter.build_query_conditions(
            before_factory=_before,
            after_factory=_after,
            equals_factory=_equals,
        )

        compiled = [condition().compile() for condition in conditions]
        assert [str(c) for c in compiled] == [expected_sql]
        assert [c.params for c in compiled] == [{"created_at_1": _DT}]
