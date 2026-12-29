"""Query conditions for app config fragment rows."""

from __future__ import annotations

from collections.abc import Sequence
from datetime import datetime

import sqlalchemy as sa

from ai.backend.common.data.app_config.types import AppConfigScopeType
from ai.backend.common.data.entity.app_config_fragment import AppConfigFragmentID
from ai.backend.common.data.entity.domain import DomainID
from ai.backend.common.data.entity.user import UserID
from ai.backend.common.data.filter_specs import StringMatchSpec, UUIDEqualMatchSpec, UUIDInMatchSpec
from ai.backend.manager.models.app_config_fragment.row import AppConfigFragmentRow
from ai.backend.manager.models.clauses import QueryCondition
from ai.backend.manager.models.condition_utils import make_string_in_factory

__all__ = ("AppConfigFragmentConditions",)


class AppConfigFragmentConditions:
    @staticmethod
    def by_config_name_contains(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = AppConfigFragmentRow.config_name.icontains(spec.value, autoescape=True)
            else:
                condition = AppConfigFragmentRow.config_name.contains(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_config_name_equals(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = sa.func.lower(AppConfigFragmentRow.config_name) == spec.value.lower()
            else:
                condition = AppConfigFragmentRow.config_name == spec.value
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_config_name_starts_with(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = AppConfigFragmentRow.config_name.istartswith(
                    spec.value, autoescape=True
                )
            else:
                condition = AppConfigFragmentRow.config_name.startswith(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_config_name_ends_with(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = AppConfigFragmentRow.config_name.iendswith(spec.value, autoescape=True)
            else:
                condition = AppConfigFragmentRow.config_name.endswith(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    by_config_name_in = staticmethod(make_string_in_factory(AppConfigFragmentRow.config_name))

    @staticmethod
    def by_id_equals(spec: UUIDEqualMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            condition = AppConfigFragmentRow.id == spec.value
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_id_in(spec: UUIDInMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            condition = AppConfigFragmentRow.id.in_(spec.values)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_ids(fragment_ids: Sequence[AppConfigFragmentID]) -> QueryCondition:
        """Fragments whose id is one of ``fragment_ids``, for batch loading by id."""

        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return AppConfigFragmentRow.id.in_(list(fragment_ids))

        return inner

    @staticmethod
    def by_config_names(config_names: Sequence[str]) -> QueryCondition:
        """Fragments whose ``config_name`` is one of ``config_names``.

        The plain-name membership filter the merged read AND-combines with a visibility
        filter — kept separate from the ``by_*_visibility`` scope builders.
        """

        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return AppConfigFragmentRow.config_name.in_(list(config_names))

        return inner

    # --- scope_type enum filters ---

    @staticmethod
    def by_scope_type_equals(scope_type: AppConfigScopeType) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return AppConfigFragmentRow.scope_type == scope_type

        return inner

    @staticmethod
    def by_scope_type_not_equals(scope_type: AppConfigScopeType) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return AppConfigFragmentRow.scope_type != scope_type

        return inner

    @staticmethod
    def by_scope_type_in(scope_types: Sequence[AppConfigScopeType]) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return AppConfigFragmentRow.scope_type.in_(list(scope_types))

        return inner

    @staticmethod
    def by_scope_type_not_in(scope_types: Sequence[AppConfigScopeType]) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return AppConfigFragmentRow.scope_type.notin_(list(scope_types))

        return inner

    # --- scope_id filter ---

    @staticmethod
    def by_scope_id_equals(spec: UUIDEqualMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            condition = AppConfigFragmentRow.scope_id == spec.value
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    # --- per-scope visibility filters (one scope_type each), independent of config_name ---

    @staticmethod
    def by_public_visibility() -> QueryCondition:
        """The ``public`` scope (public has no per-entity scope_id)."""

        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return AppConfigFragmentRow.scope_type == AppConfigScopeType.PUBLIC

        return inner

    # Matches the row's own scope columns, not the ownership graph: the graph answers what a
    # scope reaches, and a domain reaches every fragment its users hold.
    @staticmethod
    def by_domain_visibility(domain_id: DomainID) -> QueryCondition:
        """The ``domain`` scope for ``domain_id``."""

        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return sa.and_(
                AppConfigFragmentRow.scope_type == AppConfigScopeType.DOMAIN,
                AppConfigFragmentRow.scope_id == domain_id,
            )

        return inner

    # Matches the row's own scope columns, not the ownership graph, as by_domain_visibility.
    @staticmethod
    def by_user_visibility(user_id: UserID) -> QueryCondition:
        """The ``user`` scope for ``user_id``."""

        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return sa.and_(
                AppConfigFragmentRow.scope_type == AppConfigScopeType.USER,
                AppConfigFragmentRow.scope_id == user_id,
            )

        return inner

    # --- created_at / updated_at datetime filters ---

    @staticmethod
    def by_created_at_before(dt: datetime) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return AppConfigFragmentRow.created_at < dt

        return inner

    @staticmethod
    def by_created_at_after(dt: datetime) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return AppConfigFragmentRow.created_at > dt

        return inner

    @staticmethod
    def by_created_at_equals(dt: datetime) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return AppConfigFragmentRow.created_at == dt

        return inner

    @staticmethod
    def by_updated_at_before(dt: datetime) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return AppConfigFragmentRow.updated_at < dt

        return inner

    @staticmethod
    def by_updated_at_after(dt: datetime) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return AppConfigFragmentRow.updated_at > dt

        return inner

    @staticmethod
    def by_updated_at_equals(dt: datetime) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return AppConfigFragmentRow.updated_at == dt

        return inner
