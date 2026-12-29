from __future__ import annotations

import uuid
from collections.abc import Collection
from datetime import datetime
from typing import TYPE_CHECKING

import sqlalchemy as sa

from ai.backend.manager.data.auth.login_session_types import (
    LoginAttemptResult,
    LoginSessionStatus,
)
from ai.backend.manager.models.clauses import QueryCondition, QueryOrder
from ai.backend.manager.models.condition_utils import make_string_in_factory
from ai.backend.manager.models.login_session.row import LoginHistoryRow, LoginSessionRow

if TYPE_CHECKING:
    from ai.backend.common.data.filter_specs import (
        StringMatchSpec,
        UUIDEqualMatchSpec,
        UUIDInMatchSpec,
    )


class LoginSessionConditions:
    """Query conditions for login sessions."""

    @staticmethod
    def by_ids(session_ids: Collection[uuid.UUID]) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return LoginSessionRow.id.in_(session_ids)

        return inner

    @staticmethod
    def by_id_equals(spec: UUIDEqualMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            condition = LoginSessionRow.id == spec.value
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_id_in(spec: UUIDInMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            condition = LoginSessionRow.id.in_(spec.values)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    # --- user_id UUID filters ---

    @staticmethod
    def by_user_id_equals(spec: UUIDEqualMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            condition = LoginSessionRow.user_id == spec.value
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_user_id_in(spec: UUIDInMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            condition = LoginSessionRow.user_id.in_(spec.values)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    # --- status enum filters ---

    @staticmethod
    def by_status_equals(status: str | LoginSessionStatus) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return LoginSessionRow.status == status

        return inner

    @staticmethod
    def by_status_in(statuses: Collection[str | LoginSessionStatus]) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return LoginSessionRow.status.in_(statuses)

        return inner

    @staticmethod
    def by_status_not_in(statuses: Collection[str | LoginSessionStatus]) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return LoginSessionRow.status.notin_(statuses)

        return inner

    # --- access_key string filters ---

    @staticmethod
    def by_access_key_contains(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = LoginSessionRow.access_key.icontains(spec.value, autoescape=True)
            else:
                condition = LoginSessionRow.access_key.contains(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_access_key_equals(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = sa.func.lower(LoginSessionRow.access_key) == spec.value.lower()
            else:
                condition = LoginSessionRow.access_key == spec.value
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_access_key_starts_with(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = LoginSessionRow.access_key.istartswith(spec.value, autoescape=True)
            else:
                condition = LoginSessionRow.access_key.startswith(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_access_key_ends_with(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = LoginSessionRow.access_key.iendswith(spec.value, autoescape=True)
            else:
                condition = LoginSessionRow.access_key.endswith(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    by_access_key_in = staticmethod(make_string_in_factory(LoginSessionRow.access_key))

    # --- created_at datetime filters ---

    @staticmethod
    def by_created_at_before(dt: datetime) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return LoginSessionRow.created_at < dt

        return inner

    @staticmethod
    def by_created_at_after(dt: datetime) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return LoginSessionRow.created_at > dt

        return inner

    @staticmethod
    def by_created_at_equals(dt: datetime) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return LoginSessionRow.created_at == dt

        return inner

    # --- last_accessed_at datetime filters ---

    @staticmethod
    def by_last_accessed_at_before(dt: datetime) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return LoginSessionRow.last_accessed_at < dt

        return inner

    @staticmethod
    def by_last_accessed_at_after(dt: datetime) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return LoginSessionRow.last_accessed_at > dt

        return inner

    @staticmethod
    def by_last_accessed_at_equals(dt: datetime) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return LoginSessionRow.last_accessed_at == dt

        return inner


class LoginSessionOrders:
    """Query orders for login sessions."""

    @staticmethod
    def created_at(ascending: bool = True) -> QueryOrder:
        if ascending:
            return LoginSessionRow.created_at.asc()
        return LoginSessionRow.created_at.desc()

    @staticmethod
    def status(ascending: bool = True) -> QueryOrder:
        if ascending:
            return LoginSessionRow.status.asc()
        return LoginSessionRow.status.desc()

    @staticmethod
    def last_accessed_at(ascending: bool = True) -> QueryOrder:
        if ascending:
            return LoginSessionRow.last_accessed_at.asc()
        return LoginSessionRow.last_accessed_at.desc()


class LoginHistoryConditions:
    """Query conditions for login history."""

    @staticmethod
    def by_ids(history_ids: Collection[uuid.UUID]) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return LoginHistoryRow.id.in_(history_ids)

        return inner

    @staticmethod
    def by_id_equals(spec: UUIDEqualMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            condition = LoginHistoryRow.id == spec.value
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_id_in(spec: UUIDInMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            condition = LoginHistoryRow.id.in_(spec.values)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    # --- result enum filters ---

    @staticmethod
    def by_result_equals(result: str | LoginAttemptResult) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return LoginHistoryRow.result == result

        return inner

    @staticmethod
    def by_result_in(results: Collection[str | LoginAttemptResult]) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return LoginHistoryRow.result.in_(results)

        return inner

    @staticmethod
    def by_result_not_in(results: Collection[str | LoginAttemptResult]) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return LoginHistoryRow.result.notin_(results)

        return inner

    # --- domain_name string filters ---

    @staticmethod
    def by_domain_name_contains(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = LoginHistoryRow.domain_name.icontains(spec.value, autoescape=True)
            else:
                condition = LoginHistoryRow.domain_name.contains(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_domain_name_equals(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = sa.func.lower(LoginHistoryRow.domain_name) == spec.value.lower()
            else:
                condition = LoginHistoryRow.domain_name == spec.value
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_domain_name_starts_with(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = LoginHistoryRow.domain_name.istartswith(spec.value, autoescape=True)
            else:
                condition = LoginHistoryRow.domain_name.startswith(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_domain_name_ends_with(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = LoginHistoryRow.domain_name.iendswith(spec.value, autoescape=True)
            else:
                condition = LoginHistoryRow.domain_name.endswith(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    by_domain_name_in = staticmethod(make_string_in_factory(LoginHistoryRow.domain_name))

    # --- created_at datetime filters ---

    @staticmethod
    def by_created_at_before(dt: datetime) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return LoginHistoryRow.created_at < dt

        return inner

    @staticmethod
    def by_created_at_after(dt: datetime) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return LoginHistoryRow.created_at > dt

        return inner

    @staticmethod
    def by_created_at_equals(dt: datetime) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return LoginHistoryRow.created_at == dt

        return inner


class LoginHistoryOrders:
    """Query orders for login history."""

    @staticmethod
    def created_at(ascending: bool = True) -> QueryOrder:
        if ascending:
            return LoginHistoryRow.created_at.asc()
        return LoginHistoryRow.created_at.desc()

    @staticmethod
    def result(ascending: bool = True) -> QueryOrder:
        if ascending:
            return LoginHistoryRow.result.asc()
        return LoginHistoryRow.result.desc()

    @staticmethod
    def domain_name(ascending: bool = True) -> QueryOrder:
        if ascending:
            return LoginHistoryRow.domain_name.asc()
        return LoginHistoryRow.domain_name.desc()
