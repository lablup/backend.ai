"""Query conditions for image rows."""

from __future__ import annotations

import uuid
from collections.abc import Collection
from datetime import datetime

import sqlalchemy as sa

from ai.backend.common.data.filter_specs import (
    StringInMatchSpec,
    StringMatchSpec,
    UUIDEqualMatchSpec,
    UUIDInMatchSpec,
)
from ai.backend.common.types import ImageID
from ai.backend.manager.data.image.types import ImageStatus
from ai.backend.manager.models.condition_utils import make_string_in_factory
from ai.backend.manager.models.image import ImageAliasRow, ImageRow
from ai.backend.manager.repositories.base import QueryCondition


class ImageConditions:
    """Query conditions for images."""

    @staticmethod
    def by_ids(image_ids: Collection[ImageID]) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return ImageRow.id.in_(image_ids)

        return inner

    @staticmethod
    def by_id_equals(spec: UUIDEqualMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            condition = ImageRow.id == spec.value
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_id_in(spec: UUIDInMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            condition = ImageRow.id.in_(spec.values)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_canonicals(canonicals: Collection[str]) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return ImageRow.name.in_(canonicals)

        return inner

    @staticmethod
    def by_statuses(statuses: Collection[ImageStatus]) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return ImageRow.status.in_(statuses)

        return inner

    @staticmethod
    def by_status_equals(status: ImageStatus) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return ImageRow.status == status

        return inner

    @staticmethod
    def by_status_not_equals(status: ImageStatus) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return ImageRow.status != status

        return inner

    @staticmethod
    def by_status_not_in(statuses: Collection[ImageStatus]) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return ImageRow.status.not_in(statuses)

        return inner

    @staticmethod
    def by_architecture(architecture: str) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return ImageRow.architecture == architecture

        return inner

    @staticmethod
    def by_registry_id(registry_id: uuid.UUID) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return ImageRow.registry_id == registry_id

        return inner

    @staticmethod
    def by_registry_id_equals(spec: UUIDEqualMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            condition = ImageRow.registry_id == spec.value
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_registry_id_in(spec: UUIDInMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            condition = ImageRow.registry_id.in_(spec.values)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    # String filter factories for name
    @staticmethod
    def by_name_contains(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = ImageRow.name.icontains(spec.value, autoescape=True)
            else:
                condition = ImageRow.name.contains(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_name_equals(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = sa.func.lower(ImageRow.name) == spec.value.lower()
            else:
                condition = ImageRow.name == spec.value
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_name_starts_with(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = ImageRow.name.istartswith(spec.value, autoescape=True)
            else:
                condition = ImageRow.name.startswith(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_name_ends_with(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = ImageRow.name.iendswith(spec.value, autoescape=True)
            else:
                condition = ImageRow.name.endswith(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    # String filter factories for architecture
    @staticmethod
    def by_architecture_contains(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = ImageRow.architecture.icontains(spec.value, autoescape=True)
            else:
                condition = ImageRow.architecture.contains(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_architecture_equals(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = sa.func.lower(ImageRow.architecture) == spec.value.lower()
            else:
                condition = ImageRow.architecture == spec.value
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_architecture_starts_with(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = ImageRow.architecture.istartswith(spec.value, autoescape=True)
            else:
                condition = ImageRow.architecture.startswith(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_architecture_ends_with(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = ImageRow.architecture.iendswith(spec.value, autoescape=True)
            else:
                condition = ImageRow.architecture.endswith(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    by_name_in = staticmethod(make_string_in_factory(ImageRow.name))
    by_architecture_in = staticmethod(make_string_in_factory(ImageRow.architecture))

    @staticmethod
    def by_alias_in(spec: StringInMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            subq = sa.select(sa.literal(1)).where(ImageAliasRow.image_id == ImageRow.id)
            if spec.case_insensitive:
                subq = subq.where(
                    sa.func.lower(ImageAliasRow.alias).in_([v.lower() for v in spec.values])
                )
            else:
                subq = subq.where(ImageAliasRow.alias.in_(spec.values))
            condition: sa.sql.expression.ColumnElement[bool] = sa.exists(subq)
            if spec.negated:
                condition = ~condition
            return condition

        return inner

    # DateTime filter factories for last_used_at column
    @staticmethod
    def by_last_used_before(dt: datetime) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return ImageRow.last_used_at < dt

        return inner

    @staticmethod
    def by_last_used_after(dt: datetime) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return ImageRow.last_used_at > dt

        return inner

    # String filter factories for alias (exists subquery-based)
    @staticmethod
    def by_alias_contains(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            subq = sa.select(sa.literal(1)).where(ImageAliasRow.image_id == ImageRow.id)
            if spec.case_insensitive:
                subq = subq.where(ImageAliasRow.alias.icontains(spec.value, autoescape=True))
            else:
                subq = subq.where(ImageAliasRow.alias.contains(spec.value, autoescape=True))
            condition: sa.sql.expression.ColumnElement[bool] = sa.exists(subq)
            if spec.negated:
                condition = ~condition
            return condition

        return inner

    @staticmethod
    def by_alias_equals(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            subq = sa.select(sa.literal(1)).where(ImageAliasRow.image_id == ImageRow.id)
            if spec.case_insensitive:
                subq = subq.where(sa.func.lower(ImageAliasRow.alias) == spec.value.lower())
            else:
                subq = subq.where(ImageAliasRow.alias == spec.value)
            condition: sa.sql.expression.ColumnElement[bool] = sa.exists(subq)
            if spec.negated:
                condition = ~condition
            return condition

        return inner

    @staticmethod
    def by_alias_starts_with(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            subq = sa.select(sa.literal(1)).where(ImageAliasRow.image_id == ImageRow.id)
            if spec.case_insensitive:
                subq = subq.where(ImageAliasRow.alias.istartswith(spec.value, autoescape=True))
            else:
                subq = subq.where(ImageAliasRow.alias.startswith(spec.value, autoescape=True))
            condition: sa.sql.expression.ColumnElement[bool] = sa.exists(subq)
            if spec.negated:
                condition = ~condition
            return condition

        return inner

    @staticmethod
    def by_alias_ends_with(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            subq = sa.select(sa.literal(1)).where(ImageAliasRow.image_id == ImageRow.id)
            if spec.case_insensitive:
                subq = subq.where(ImageAliasRow.alias.iendswith(spec.value, autoescape=True))
            else:
                subq = subq.where(ImageAliasRow.alias.endswith(spec.value, autoescape=True))
            condition: sa.sql.expression.ColumnElement[bool] = sa.exists(subq)
            if spec.negated:
                condition = ~condition
            return condition

        return inner


class ImageAliasConditions:
    """Query conditions for image aliases."""

    @staticmethod
    def by_ids(alias_ids: Collection[uuid.UUID]) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return ImageAliasRow.id.in_(alias_ids)

        return inner

    @staticmethod
    def by_image_ids(image_ids: Collection[ImageID]) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return ImageAliasRow.image_id.in_(image_ids)

        return inner

    # String filter factories for alias
    @staticmethod
    def by_alias_contains(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = ImageAliasRow.alias.icontains(spec.value, autoescape=True)
            else:
                condition = ImageAliasRow.alias.contains(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_alias_equals(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = sa.func.lower(ImageAliasRow.alias) == spec.value.lower()
            else:
                condition = ImageAliasRow.alias == spec.value
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_alias_starts_with(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = ImageAliasRow.alias.istartswith(spec.value, autoescape=True)
            else:
                condition = ImageAliasRow.alias.startswith(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_alias_ends_with(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = ImageAliasRow.alias.iendswith(spec.value, autoescape=True)
            else:
                condition = ImageAliasRow.alias.endswith(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    by_alias_in = staticmethod(make_string_in_factory(ImageAliasRow.alias))
