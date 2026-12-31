"""
Base adapters for converting DTOs to repository query objects.
Provides reusable conversion logic for common patterns.
"""

from __future__ import annotations

from collections.abc import Callable
from typing import Any, final

from ai.backend.common.data.filter_specs import (
    StringInMatchSpec,
    StringMatchSpec,
    UUIDEqualMatchSpec,
    UUIDInMatchSpec,
)
from ai.backend.common.dto.manager.query import ArrayFilter, IntFilter, StringFilter, UUIDFilter
from ai.backend.manager.repositories.base import QueryCondition, combine_conditions_and


class BaseFilterAdapter:
    """Base adapter providing common filter conversion utilities."""

    @final
    def convert_string_filter(
        self,
        string_filter: StringFilter,
        contains_factory: Callable[[StringMatchSpec], QueryCondition],
        equals_factory: Callable[[StringMatchSpec], QueryCondition],
        starts_with_factory: Callable[[StringMatchSpec], QueryCondition],
        ends_with_factory: Callable[[StringMatchSpec], QueryCondition],
        in_factory: Callable[[StringInMatchSpec], QueryCondition],
    ) -> QueryCondition | None:
        """
        Convert StringFilter to QueryCondition using provided factory callables.

        The method signature matches GraphQL StringFilter.build_query_condition for consistency.

        Args:
            string_filter: The string filter to convert
            contains_factory: Factory for LIKE '%value%' operations
            equals_factory: Factory for exact match (=) operations
            starts_with_factory: Factory for LIKE 'value%' operations
            ends_with_factory: Factory for LIKE '%value' operations
            in_factory: Factory for IN (list membership) operations

        Returns:
            QueryCondition that applies every operation set, None if no field is set
        """
        return string_filter.build_query_condition(
            contains_factory=contains_factory,
            equals_factory=equals_factory,
            starts_with_factory=starts_with_factory,
            ends_with_factory=ends_with_factory,
            in_factory=in_factory,
        )

    @final
    def convert_uuid_filter(
        self,
        uuid_filter: UUIDFilter,
        equals_factory: Callable[[UUIDEqualMatchSpec], QueryCondition],
        in_factory: Callable[[UUIDInMatchSpec], QueryCondition],
    ) -> QueryCondition | None:
        """
        Convert UUIDFilter to QueryCondition using provided factory callables.

        Args:
            uuid_filter: The UUID filter to convert
            equals_factory: Factory for equality operations (=, !=)
            in_factory: Factory for IN operations (IN, NOT IN)

        Returns:
            QueryCondition that applies every operation set, None if no field is set
        """
        return uuid_filter.build_query_condition(
            equals_factory=equals_factory, in_factory=in_factory
        )

    @final
    def convert_int_filter(
        self,
        int_filter: IntFilter,
        int_conditions: Any,
    ) -> QueryCondition | None:
        """Convert IntFilter to QueryCondition using a conditions class.

        The ``int_conditions`` object must have ``equals``, ``not_equals``,
        ``gt``, ``gte``, ``lt``, ``lte`` factory methods (as produced by
        ``_make_int_conditions`` in conditions modules).

        Args:
            int_filter: The integer filter to convert.
            int_conditions: Object with factory methods for each comparison.

        Returns:
            QueryCondition that applies every comparison set, None if no field is set.
        """
        conditions = int_filter.build_query_conditions(
            equals_factory=int_conditions.equals,
            not_equals_factory=int_conditions.not_equals,
            greater_than_factory=int_conditions.gt,
            greater_than_or_equal_factory=int_conditions.gte,
            less_than_factory=int_conditions.lt,
            less_than_or_equal_factory=int_conditions.lte,
        )
        if not conditions:
            return None
        return combine_conditions_and(conditions)

    @final
    def convert_array_filter(
        self,
        array_filter: ArrayFilter[Any],
        contains_factory: Callable[[Any], QueryCondition],
        contains_any_factory: Callable[[list[Any]], QueryCondition],
        contains_all_factory: Callable[[list[Any]], QueryCondition],
    ) -> QueryCondition | None:
        """Convert an ArrayFilter to a QueryCondition.

        Args:
            array_filter: The array filter to convert.
            contains_factory: Factory for "column contains this single value".
            contains_any_factory: Factory for "column contains ANY of these values".
            contains_all_factory: Factory for "column contains ALL of these values".

        Returns:
            QueryCondition if any filter field is set, None otherwise.
        """
        return array_filter.build_query_condition(
            contains_factory=contains_factory,
            contains_any_factory=contains_any_factory,
            contains_all_factory=contains_all_factory,
        )
