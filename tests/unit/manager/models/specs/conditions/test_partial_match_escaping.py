from __future__ import annotations

from collections.abc import Callable
from dataclasses import dataclass

import pytest
import sqlalchemy as sa

from ai.backend.common.data.filter_specs import StringMatchSpec
from ai.backend.manager.models import condition_utils
from ai.backend.manager.models.app_config_allow_list.conditions import AppConfigAllowListConditions
from ai.backend.manager.models.app_config_definition.conditions import AppConfigDefinitionConditions
from ai.backend.manager.models.app_config_fragment.conditions import AppConfigFragmentConditions
from ai.backend.manager.models.clauses import QueryCondition
from ai.backend.manager.models.specs.conditions import string
from ai.backend.manager.repositories.auth.options import (
    LoginHistoryConditions,
    LoginSessionConditions,
)

type Render = Callable[[sa.sql.ClauseElement], str]
type StringMatchFactory = Callable[[StringMatchSpec], QueryCondition]

_VALUE_WITH_WILDCARDS = "a_b%c/d\\"
_ESCAPED_LITERAL = r"'a/_b/%%c//d\\'"


@dataclass(frozen=True)
class _PartialMatchCase:
    column: str
    contains: StringMatchFactory
    starts_with: StringMatchFactory
    ends_with: StringMatchFactory


@pytest.mark.parametrize(
    "case",
    [
        _PartialMatchCase(
            column="spec_column",
            contains=string.StringConditions(sa.column("spec_column", sa.String)).contains,
            starts_with=string.StringConditions(sa.column("spec_column", sa.String)).starts_with,
            ends_with=string.StringConditions(sa.column("spec_column", sa.String)).ends_with,
        ),
        _PartialMatchCase(
            column="utils_column",
            contains=condition_utils.StringConditions(
                sa.column("utils_column", sa.String)
            ).contains,
            starts_with=condition_utils.StringConditions(
                sa.column("utils_column", sa.String)
            ).starts_with,
            ends_with=condition_utils.StringConditions(
                sa.column("utils_column", sa.String)
            ).ends_with,
        ),
        _PartialMatchCase(
            column="app_config_allow_list.config_name",
            contains=AppConfigAllowListConditions.by_config_name_contains,
            starts_with=AppConfigAllowListConditions.by_config_name_starts_with,
            ends_with=AppConfigAllowListConditions.by_config_name_ends_with,
        ),
        _PartialMatchCase(
            column="app_config_definitions.config_name",
            contains=AppConfigDefinitionConditions.by_config_name_contains,
            starts_with=AppConfigDefinitionConditions.by_config_name_starts_with,
            ends_with=AppConfigDefinitionConditions.by_config_name_ends_with,
        ),
        _PartialMatchCase(
            column="app_config_fragments.config_name",
            contains=AppConfigFragmentConditions.by_config_name_contains,
            starts_with=AppConfigFragmentConditions.by_config_name_starts_with,
            ends_with=AppConfigFragmentConditions.by_config_name_ends_with,
        ),
        _PartialMatchCase(
            column="login_sessions.access_key",
            contains=LoginSessionConditions.by_access_key_contains,
            starts_with=LoginSessionConditions.by_access_key_starts_with,
            ends_with=LoginSessionConditions.by_access_key_ends_with,
        ),
        _PartialMatchCase(
            column="login_history.domain_name",
            contains=LoginHistoryConditions.by_domain_name_contains,
            starts_with=LoginHistoryConditions.by_domain_name_starts_with,
            ends_with=LoginHistoryConditions.by_domain_name_ends_with,
        ),
    ],
    ids=lambda case: case.column,
)
class TestPartialMatchEscaping:
    def test_case_sensitive_match(self, render: Render, case: _PartialMatchCase) -> None:
        spec = StringMatchSpec(_VALUE_WITH_WILDCARDS, case_insensitive=False, negated=False)

        assert (
            render(case.contains(spec)())
            == f"{case.column} LIKE '%%' || {_ESCAPED_LITERAL} || '%%' ESCAPE '/'"
        )
        assert (
            render(case.starts_with(spec)())
            == f"{case.column} LIKE {_ESCAPED_LITERAL} || '%%' ESCAPE '/'"
        )
        assert (
            render(case.ends_with(spec)())
            == f"{case.column} LIKE '%%' || {_ESCAPED_LITERAL} ESCAPE '/'"
        )

    def test_case_insensitive_match(self, render: Render, case: _PartialMatchCase) -> None:
        spec = StringMatchSpec(_VALUE_WITH_WILDCARDS, case_insensitive=True, negated=False)

        assert (
            render(case.contains(spec)())
            == f"{case.column} ILIKE '%%' || {_ESCAPED_LITERAL} || '%%' ESCAPE '/'"
        )
        assert (
            render(case.starts_with(spec)())
            == f"{case.column} ILIKE {_ESCAPED_LITERAL} || '%%' ESCAPE '/'"
        )
        assert (
            render(case.ends_with(spec)())
            == f"{case.column} ILIKE '%%' || {_ESCAPED_LITERAL} ESCAPE '/'"
        )
