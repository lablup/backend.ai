from __future__ import annotations

import uuid
from collections.abc import Callable
from typing import Any

import pytest
import sqlalchemy as sa

from ai.backend.common.data.filter_specs import (
    StringInMatchSpec,
    StringMatchSpec,
    UUIDEqualMatchSpec,
    UUIDInMatchSpec,
)
from ai.backend.common.dto.manager.query import StringFilter, UUIDFilter

FIRST_ID = uuid.UUID("00000000-0000-0000-0000-000000000001")
SECOND_ID = uuid.UUID("00000000-0000-0000-0000-000000000002")

type Condition = Callable[[], sa.ColumnElement[bool]]


def _recorded(operation: str, spec: Any) -> Condition:
    flags = "".join([
        "i_" if getattr(spec, "case_insensitive", False) else "",
        "not_" if spec.negated else "",
    ])
    return lambda: sa.column(f"{flags}{operation}", sa.Boolean)


def _build_string_condition(string_filter: StringFilter) -> Condition | None:
    def factory(operation: str) -> Callable[[StringMatchSpec], Condition]:
        return lambda spec: _recorded(operation, spec)

    def in_factory(spec: StringInMatchSpec) -> Condition:
        return _recorded("in", spec)

    return string_filter.build_query_condition(
        contains_factory=factory("contains"),
        equals_factory=factory("equals"),
        starts_with_factory=factory("starts_with"),
        ends_with_factory=factory("ends_with"),
        in_factory=in_factory,
    )


def _build_uuid_condition(uuid_filter: UUIDFilter) -> Condition | None:
    def equals_factory(spec: UUIDEqualMatchSpec) -> Condition:
        return _recorded("equals", spec)

    def in_factory(spec: UUIDInMatchSpec) -> Condition:
        return _recorded("in", spec)

    return uuid_filter.build_query_condition(equals_factory=equals_factory, in_factory=in_factory)


class TestStringFilter:
    @pytest.mark.parametrize(
        ("filter_input", "expected_sql"),
        [
            ({"starts_with": "a"}, "starts_with"),
            ({"starts_with": "a", "not_contains": "1"}, "not_contains AND starts_with"),
            ({"contains": "a", "i_not_equals": "b"}, "i_not_equals AND contains"),
            ({"i_in": ["a"], "not_in": ["b"]}, "not_in AND i_in"),
            (
                {"in": ["a"], "not_ends_with": "b", "i_contains": "c"},
                'i_contains AND not_ends_with AND "in"',
            ),
        ],
    )
    def test_every_set_operation_applies(
        self, filter_input: dict[str, Any], expected_sql: str
    ) -> None:
        condition = _build_string_condition(StringFilter.model_validate(filter_input))

        assert condition is not None
        assert str(condition()) == expected_sql

    def test_no_operation_builds_nothing(self) -> None:
        assert _build_string_condition(StringFilter()) is None


class TestUUIDFilter:
    @pytest.mark.parametrize(
        ("filter_input", "expected_sql"),
        [
            ({"not_equals": FIRST_ID}, "not_equals"),
            ({"in": [FIRST_ID, SECOND_ID], "not_equals": FIRST_ID}, 'not_equals AND "in"'),
            ({"not_in": [SECOND_ID], "in": [FIRST_ID]}, '"in" AND not_in'),
        ],
    )
    def test_every_set_operation_applies(
        self, filter_input: dict[str, Any], expected_sql: str
    ) -> None:
        condition = _build_uuid_condition(UUIDFilter.model_validate(filter_input))

        assert condition is not None
        assert str(condition()) == expected_sql

    def test_no_operation_builds_nothing(self) -> None:
        assert _build_uuid_condition(UUIDFilter()) is None
