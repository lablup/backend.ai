"""Query conditions for resource preset rows."""

from __future__ import annotations

import sqlalchemy as sa

from ai.backend.common.data.filter_specs import StringMatchSpec
from ai.backend.manager.models.condition_utils import make_string_in_factory
from ai.backend.manager.models.resource_preset.row import ResourcePresetRow
from ai.backend.manager.repositories.base import QueryCondition

__all__ = ("ResourcePresetConditions",)


class ResourcePresetConditions:
    """Query conditions for resource presets."""

    @staticmethod
    def by_name_contains(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = ResourcePresetRow.name.icontains(spec.value, autoescape=True)
            else:
                condition = ResourcePresetRow.name.contains(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_name_equals(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = sa.func.lower(ResourcePresetRow.name) == spec.value.lower()
            else:
                condition = ResourcePresetRow.name == spec.value
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_name_starts_with(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = ResourcePresetRow.name.istartswith(spec.value, autoescape=True)
            else:
                condition = ResourcePresetRow.name.startswith(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_name_ends_with(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = ResourcePresetRow.name.iendswith(spec.value, autoescape=True)
            else:
                condition = ResourcePresetRow.name.endswith(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_resource_group_name_contains(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = ResourcePresetRow.scaling_group_name.icontains(
                    spec.value, autoescape=True
                )
            else:
                condition = ResourcePresetRow.scaling_group_name.contains(
                    spec.value, autoescape=True
                )
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_resource_group_name_equals(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = (
                    sa.func.lower(ResourcePresetRow.scaling_group_name) == spec.value.lower()
                )
            else:
                condition = ResourcePresetRow.scaling_group_name == spec.value
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_resource_group_name_starts_with(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = ResourcePresetRow.scaling_group_name.istartswith(
                    spec.value, autoescape=True
                )
            else:
                condition = ResourcePresetRow.scaling_group_name.startswith(
                    spec.value, autoescape=True
                )
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_resource_group_name_ends_with(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = ResourcePresetRow.scaling_group_name.iendswith(
                    spec.value, autoescape=True
                )
            else:
                condition = ResourcePresetRow.scaling_group_name.endswith(
                    spec.value, autoescape=True
                )
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    by_name_in = staticmethod(make_string_in_factory(ResourcePresetRow.name))
    by_resource_group_name_in = staticmethod(
        make_string_in_factory(ResourcePresetRow.scaling_group_name)
    )
