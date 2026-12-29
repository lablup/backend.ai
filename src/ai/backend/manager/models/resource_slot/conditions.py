"""Query conditions for resource slot rows."""

from __future__ import annotations

import uuid

import sqlalchemy as sa

from ai.backend.common.data.filter_specs import StringMatchSpec, UUIDEqualMatchSpec, UUIDInMatchSpec
from ai.backend.manager.models.condition_utils import make_string_in_factory
from ai.backend.manager.models.resource_slot.row import (
    AgentResourceRow,
    DeploymentRevisionResourceSlotRow,
    PresetResourceSlotRow,
    ResourceAllocationRow,
    ResourceSlotTypeRow,
)
from ai.backend.manager.repositories.base import QueryCondition


class ResourceSlotTypeConditions:
    """Query condition factories for filtering resource slot type rows."""

    @staticmethod
    def by_slot_name_contains(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = ResourceSlotTypeRow.slot_name.icontains(spec.value, autoescape=True)
            else:
                condition = ResourceSlotTypeRow.slot_name.contains(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_slot_name_equals(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = sa.func.lower(ResourceSlotTypeRow.slot_name) == spec.value.lower()
            else:
                condition = ResourceSlotTypeRow.slot_name == spec.value
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_slot_name_starts_with(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = ResourceSlotTypeRow.slot_name.istartswith(spec.value, autoescape=True)
            else:
                condition = ResourceSlotTypeRow.slot_name.startswith(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_slot_name_ends_with(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = ResourceSlotTypeRow.slot_name.iendswith(spec.value, autoescape=True)
            else:
                condition = ResourceSlotTypeRow.slot_name.endswith(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    by_slot_name_in = staticmethod(make_string_in_factory(ResourceSlotTypeRow.slot_name))
    by_slot_type_in = staticmethod(make_string_in_factory(ResourceSlotTypeRow.slot_type))

    @staticmethod
    def by_slot_type_contains(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = ResourceSlotTypeRow.slot_type.icontains(spec.value, autoescape=True)
            else:
                condition = ResourceSlotTypeRow.slot_type.contains(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_slot_type_equals(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = sa.func.lower(ResourceSlotTypeRow.slot_type) == spec.value.lower()
            else:
                condition = ResourceSlotTypeRow.slot_type == spec.value
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_slot_type_starts_with(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = ResourceSlotTypeRow.slot_type.istartswith(spec.value, autoescape=True)
            else:
                condition = ResourceSlotTypeRow.slot_type.startswith(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_slot_type_ends_with(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = ResourceSlotTypeRow.slot_type.iendswith(spec.value, autoescape=True)
            else:
                condition = ResourceSlotTypeRow.slot_type.endswith(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_display_name_contains(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = ResourceSlotTypeRow.display_name.icontains(spec.value, autoescape=True)
            else:
                condition = ResourceSlotTypeRow.display_name.contains(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_display_name_equals(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = sa.func.lower(ResourceSlotTypeRow.display_name) == spec.value.lower()
            else:
                condition = ResourceSlotTypeRow.display_name == spec.value
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_display_name_starts_with(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = ResourceSlotTypeRow.display_name.istartswith(
                    spec.value, autoescape=True
                )
            else:
                condition = ResourceSlotTypeRow.display_name.startswith(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_display_name_ends_with(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = ResourceSlotTypeRow.display_name.iendswith(spec.value, autoescape=True)
            else:
                condition = ResourceSlotTypeRow.display_name.endswith(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    by_display_name_in = staticmethod(make_string_in_factory(ResourceSlotTypeRow.display_name))

    @staticmethod
    def by_cursor_forward(cursor_slot_name: str) -> QueryCondition:
        """Cursor condition for forward pagination (after cursor). slot_name is the primary key."""

        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return ResourceSlotTypeRow.slot_name > cursor_slot_name

        return inner

    @staticmethod
    def by_cursor_backward(cursor_slot_name: str) -> QueryCondition:
        """Cursor condition for backward pagination (before cursor). slot_name is the primary key."""

        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return ResourceSlotTypeRow.slot_name < cursor_slot_name

        return inner


class AgentResourceConditions:
    """Query condition factories for filtering agent resource rows."""

    @staticmethod
    def by_agent_id(agent_id: str) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return AgentResourceRow.agent_id == agent_id

        return inner

    @staticmethod
    def by_agent_id_contains(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = AgentResourceRow.agent_id.icontains(spec.value, autoescape=True)
            else:
                condition = AgentResourceRow.agent_id.contains(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_agent_id_equals(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = sa.func.lower(AgentResourceRow.agent_id) == spec.value.lower()
            else:
                condition = AgentResourceRow.agent_id == spec.value
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_agent_id_starts_with(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = AgentResourceRow.agent_id.istartswith(spec.value, autoescape=True)
            else:
                condition = AgentResourceRow.agent_id.startswith(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_agent_id_ends_with(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = AgentResourceRow.agent_id.iendswith(spec.value, autoescape=True)
            else:
                condition = AgentResourceRow.agent_id.endswith(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_slot_name_contains(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = AgentResourceRow.slot_name.icontains(spec.value, autoescape=True)
            else:
                condition = AgentResourceRow.slot_name.contains(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_slot_name_equals(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = sa.func.lower(AgentResourceRow.slot_name) == spec.value.lower()
            else:
                condition = AgentResourceRow.slot_name == spec.value
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_slot_name_starts_with(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = AgentResourceRow.slot_name.istartswith(spec.value, autoescape=True)
            else:
                condition = AgentResourceRow.slot_name.startswith(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_slot_name_ends_with(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = AgentResourceRow.slot_name.iendswith(spec.value, autoescape=True)
            else:
                condition = AgentResourceRow.slot_name.endswith(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    by_agent_id_in = staticmethod(make_string_in_factory(AgentResourceRow.agent_id))
    by_slot_name_in = staticmethod(make_string_in_factory(AgentResourceRow.slot_name))

    @staticmethod
    def by_cursor_forward(cursor_slot_name: str) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return AgentResourceRow.slot_name > cursor_slot_name

        return inner

    @staticmethod
    def by_cursor_backward(cursor_slot_name: str) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return AgentResourceRow.slot_name < cursor_slot_name

        return inner


class ResourceAllocationConditions:
    """Query condition factories for filtering resource allocation rows."""

    @staticmethod
    def by_kernel_id(kernel_id: uuid.UUID) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return ResourceAllocationRow.kernel_id == kernel_id

        return inner

    @staticmethod
    def by_slot_name_contains(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = ResourceAllocationRow.slot_name.icontains(spec.value, autoescape=True)
            else:
                condition = ResourceAllocationRow.slot_name.contains(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_slot_name_equals(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = sa.func.lower(ResourceAllocationRow.slot_name) == spec.value.lower()
            else:
                condition = ResourceAllocationRow.slot_name == spec.value
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_slot_name_starts_with(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = ResourceAllocationRow.slot_name.istartswith(spec.value, autoescape=True)
            else:
                condition = ResourceAllocationRow.slot_name.startswith(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_slot_name_ends_with(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = ResourceAllocationRow.slot_name.iendswith(spec.value, autoescape=True)
            else:
                condition = ResourceAllocationRow.slot_name.endswith(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    by_slot_name_in = staticmethod(make_string_in_factory(ResourceAllocationRow.slot_name))

    @staticmethod
    def by_cursor_forward(cursor_slot_name: str) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return ResourceAllocationRow.slot_name > cursor_slot_name

        return inner

    @staticmethod
    def by_cursor_backward(cursor_slot_name: str) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return ResourceAllocationRow.slot_name < cursor_slot_name

        return inner

    @staticmethod
    def by_kernel_id_filter_equals(spec: UUIDEqualMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.negated:
                return ResourceAllocationRow.kernel_id != spec.value
            return ResourceAllocationRow.kernel_id == spec.value

        return inner

    @staticmethod
    def by_kernel_id_filter_in(spec: UUIDInMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.negated:
                return ResourceAllocationRow.kernel_id.not_in(spec.values)
            return ResourceAllocationRow.kernel_id.in_(spec.values)

        return inner


class RevisionResourceSlotConditions:
    """Query condition factories for deployment revision resource slot rows."""

    @staticmethod
    def by_revision_id(revision_id: uuid.UUID) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return DeploymentRevisionResourceSlotRow.revision_id == revision_id

        return inner

    @staticmethod
    def by_slot_name_contains(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = DeploymentRevisionResourceSlotRow.slot_name.icontains(
                    spec.value, autoescape=True
                )
            else:
                condition = DeploymentRevisionResourceSlotRow.slot_name.contains(
                    spec.value, autoescape=True
                )
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_slot_name_equals(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = (
                    sa.func.lower(DeploymentRevisionResourceSlotRow.slot_name) == spec.value.lower()
                )
            else:
                condition = DeploymentRevisionResourceSlotRow.slot_name == spec.value
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_slot_name_starts_with(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = DeploymentRevisionResourceSlotRow.slot_name.istartswith(
                    spec.value, autoescape=True
                )
            else:
                condition = DeploymentRevisionResourceSlotRow.slot_name.startswith(
                    spec.value, autoescape=True
                )
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_slot_name_ends_with(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = DeploymentRevisionResourceSlotRow.slot_name.iendswith(
                    spec.value, autoescape=True
                )
            else:
                condition = DeploymentRevisionResourceSlotRow.slot_name.endswith(
                    spec.value, autoescape=True
                )
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    by_slot_name_in = staticmethod(
        make_string_in_factory(DeploymentRevisionResourceSlotRow.slot_name)
    )

    @staticmethod
    def by_cursor_forward(cursor_rank: str) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return ResourceSlotTypeRow.rank > int(cursor_rank)

        return inner

    @staticmethod
    def by_cursor_backward(cursor_rank: str) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return ResourceSlotTypeRow.rank < int(cursor_rank)

        return inner


class PresetResourceSlotConditions:
    """Query condition factories for preset resource slot rows."""

    @staticmethod
    def by_preset_id(preset_id: uuid.UUID) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return PresetResourceSlotRow.preset_id == preset_id

        return inner

    @staticmethod
    def by_slot_name_contains(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = PresetResourceSlotRow.slot_name.icontains(spec.value, autoescape=True)
            else:
                condition = PresetResourceSlotRow.slot_name.contains(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_slot_name_equals(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = sa.func.lower(PresetResourceSlotRow.slot_name) == spec.value.lower()
            else:
                condition = PresetResourceSlotRow.slot_name == spec.value
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_slot_name_starts_with(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = PresetResourceSlotRow.slot_name.istartswith(spec.value, autoescape=True)
            else:
                condition = PresetResourceSlotRow.slot_name.startswith(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    @staticmethod
    def by_slot_name_ends_with(spec: StringMatchSpec) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            if spec.case_insensitive:
                condition = PresetResourceSlotRow.slot_name.iendswith(spec.value, autoescape=True)
            else:
                condition = PresetResourceSlotRow.slot_name.endswith(spec.value, autoescape=True)
            if spec.negated:
                condition = sa.not_(condition)
            return condition

        return inner

    by_slot_name_in = staticmethod(make_string_in_factory(PresetResourceSlotRow.slot_name))

    @staticmethod
    def by_cursor_forward(cursor_rank: str) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return ResourceSlotTypeRow.rank > int(cursor_rank)

        return inner

    @staticmethod
    def by_cursor_backward(cursor_rank: str) -> QueryCondition:
        def inner() -> sa.sql.expression.ColumnElement[bool]:
            return ResourceSlotTypeRow.rank < int(cursor_rank)

        return inner
