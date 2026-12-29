"""Query conditions for the prometheus_query_preset domain."""

from __future__ import annotations

import uuid
from collections.abc import Collection

import sqlalchemy as sa

from ai.backend.common.data.filter_specs import (
    StringMatchSpec,
    UUIDEqualMatchSpec,
    UUIDInMatchSpec,
)
from ai.backend.manager.models.condition_utils import make_string_in_factory
from ai.backend.manager.models.prometheus_query_preset import PrometheusQueryPresetRow
from ai.backend.manager.repositories.base import QueryCondition


class PrometheusQueryPresetConditions:
    """QueryCondition factories for prometheus query preset filtering."""

    @staticmethod
    def by_ids(preset_ids: Collection[uuid.UUID]) -> QueryCondition:
        def inner() -> sa.ColumnElement[bool]:
            return PrometheusQueryPresetRow.id.in_(preset_ids)

        return inner

    @staticmethod
    def by_name_contains(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = PrometheusQueryPresetRow.name.icontains(spec.value, autoescape=True)
            else:
                condition = PrometheusQueryPresetRow.name.contains(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_name_equals(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = sa.func.lower(PrometheusQueryPresetRow.name) == spec.value.lower()
            else:
                condition = PrometheusQueryPresetRow.name == spec.value
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_name_starts_with(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = PrometheusQueryPresetRow.name.istartswith(spec.value, autoescape=True)
            else:
                condition = PrometheusQueryPresetRow.name.startswith(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_name_ends_with(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = PrometheusQueryPresetRow.name.iendswith(spec.value, autoescape=True)
            else:
                condition = PrometheusQueryPresetRow.name.endswith(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    by_name_in = staticmethod(make_string_in_factory(PrometheusQueryPresetRow.name))

    @staticmethod
    def by_category_id_equals(spec: UUIDEqualMatchSpec) -> QueryCondition:
        def inner() -> sa.ColumnElement[bool]:
            condition = PrometheusQueryPresetRow.category_id == spec.value
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_category_id_in(spec: UUIDInMatchSpec) -> QueryCondition:
        def inner() -> sa.ColumnElement[bool]:
            condition = PrometheusQueryPresetRow.category_id.in_(spec.values)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_metric_name_equals(metric_name: str) -> QueryCondition:
        def inner() -> sa.ColumnElement[bool]:
            return PrometheusQueryPresetRow.metric_name == metric_name

        return inner
