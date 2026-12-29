from __future__ import annotations

import uuid
from collections.abc import Collection
from datetime import datetime
from typing import TYPE_CHECKING

import sqlalchemy as sa

from ai.backend.manager.actions.types import OperationStatus
from ai.backend.manager.models.audit_log import AuditLogRow
from ai.backend.manager.models.condition_utils import make_string_in_factory
from ai.backend.manager.repositories.base import QueryCondition, QueryOrder

if TYPE_CHECKING:
    from ai.backend.common.data.filter_specs import StringMatchSpec


class AuditLogConditions:
    """Query conditions for audit logs."""

    @staticmethod
    def by_ids(audit_log_ids: Collection[uuid.UUID]) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return AuditLogRow.id.in_(audit_log_ids)

        return inner

    # --- entity_type string filters ---

    @staticmethod
    def by_entity_type_contains(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = AuditLogRow.entity_type.icontains(spec.value, autoescape=True)
            else:
                condition = AuditLogRow.entity_type.contains(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_entity_type_equals(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = sa.func.lower(AuditLogRow.entity_type) == spec.value.lower()
            else:
                condition = AuditLogRow.entity_type == spec.value
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_entity_type_starts_with(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = AuditLogRow.entity_type.istartswith(spec.value, autoescape=True)
            else:
                condition = AuditLogRow.entity_type.startswith(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_entity_type_ends_with(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = AuditLogRow.entity_type.iendswith(spec.value, autoescape=True)
            else:
                condition = AuditLogRow.entity_type.endswith(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    by_entity_type_in = staticmethod(make_string_in_factory(AuditLogRow.entity_type))

    # --- entity_id string filters ---

    @staticmethod
    def by_entity_id_contains(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = AuditLogRow.entity_id.icontains(spec.value, autoescape=True)
            else:
                condition = AuditLogRow.entity_id.contains(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_entity_id_equals(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = sa.func.lower(AuditLogRow.entity_id) == spec.value.lower()
            else:
                condition = AuditLogRow.entity_id == spec.value
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_entity_id_starts_with(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = AuditLogRow.entity_id.istartswith(spec.value, autoescape=True)
            else:
                condition = AuditLogRow.entity_id.startswith(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_entity_id_ends_with(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = AuditLogRow.entity_id.iendswith(spec.value, autoescape=True)
            else:
                condition = AuditLogRow.entity_id.endswith(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    by_entity_id_in = staticmethod(make_string_in_factory(AuditLogRow.entity_id))

    # --- operation string filters ---

    @staticmethod
    def by_operation_contains(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = AuditLogRow.operation.icontains(spec.value, autoescape=True)
            else:
                condition = AuditLogRow.operation.contains(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_operation_equals(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = sa.func.lower(AuditLogRow.operation) == spec.value.lower()
            else:
                condition = AuditLogRow.operation == spec.value
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_operation_starts_with(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = AuditLogRow.operation.istartswith(spec.value, autoescape=True)
            else:
                condition = AuditLogRow.operation.startswith(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_operation_ends_with(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = AuditLogRow.operation.iendswith(spec.value, autoescape=True)
            else:
                condition = AuditLogRow.operation.endswith(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    by_operation_in = staticmethod(make_string_in_factory(AuditLogRow.operation))

    # --- status enum filters ---

    @staticmethod
    def by_status_in(statuses: Collection[str | OperationStatus]) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return AuditLogRow.status.in_(statuses)

        return inner

    @staticmethod
    def by_status_not_in(statuses: Collection[str | OperationStatus]) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return AuditLogRow.status.notin_(statuses)

        return inner

    # --- created_at datetime filters ---

    @staticmethod
    def by_created_at_before(dt: datetime) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return AuditLogRow.created_at < dt

        return inner

    @staticmethod
    def by_created_at_after(dt: datetime) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return AuditLogRow.created_at > dt

        return inner

    @staticmethod
    def by_created_at_equals(dt: datetime) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return AuditLogRow.created_at == dt

        return inner

    # --- triggered_by string filters ---

    @staticmethod
    def by_triggered_by_contains(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = AuditLogRow.triggered_by.icontains(spec.value, autoescape=True)
            else:
                condition = AuditLogRow.triggered_by.contains(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_triggered_by_equals(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = sa.func.lower(AuditLogRow.triggered_by) == spec.value.lower()
            else:
                condition = AuditLogRow.triggered_by == spec.value
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_triggered_by_starts_with(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = AuditLogRow.triggered_by.istartswith(spec.value, autoescape=True)
            else:
                condition = AuditLogRow.triggered_by.startswith(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_triggered_by_ends_with(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = AuditLogRow.triggered_by.iendswith(spec.value, autoescape=True)
            else:
                condition = AuditLogRow.triggered_by.endswith(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    by_triggered_by_in = staticmethod(make_string_in_factory(AuditLogRow.triggered_by))


class AuditLogOrders:
    """Query orders for audit logs."""

    @staticmethod
    def created_at(ascending: bool = True) -> QueryOrder:
        if ascending:
            return AuditLogRow.created_at.asc()
        return AuditLogRow.created_at.desc()

    @staticmethod
    def entity_type(ascending: bool = True) -> QueryOrder:
        if ascending:
            return AuditLogRow.entity_type.asc()
        return AuditLogRow.entity_type.desc()

    @staticmethod
    def operation(ascending: bool = True) -> QueryOrder:
        if ascending:
            return AuditLogRow.operation.asc()
        return AuditLogRow.operation.desc()

    @staticmethod
    def status(ascending: bool = True) -> QueryOrder:
        if ascending:
            return AuditLogRow.status.asc()
        return AuditLogRow.status.desc()
