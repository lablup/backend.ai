"""Searcher spec for the routings table."""

from __future__ import annotations

from dataclasses import dataclass
from typing import Any, override

import sqlalchemy as sa
from sqlalchemy.orm import with_expression
from sqlalchemy.sql.base import ExecutableOption

from ai.backend.manager.data.deployment.types import ModelReplicaData, RouteData, RouteInfo
from ai.backend.manager.data.model_serving.types import RoutingData
from ai.backend.manager.models.routing.row import RoutingRow
from ai.backend.manager.models.routing.searchable_fields import ReplicaSearchableFields
from ai.backend.manager.models.scheduling_history.row import RouteHistoryRow
from ai.backend.manager.models.specs.searcher import Searcher


def last_transition_at_subquery() -> sa.ScalarSelect[Any]:
    """When the route last changed its status or sub-status, for
    ``RoutingRow.last_transition_at``. None for a route with no such history row."""
    return (
        sa.select(sa.func.max(RouteHistoryRow.created_at))
        .where(
            RouteHistoryRow.route_id == RoutingRow.id,
            sa.or_(
                RouteHistoryRow.from_status.is_distinct_from(RouteHistoryRow.to_status),
                RouteHistoryRow.from_sub_status.is_distinct_from(RouteHistoryRow.to_sub_status),
            ),
        )
        .scalar_subquery()
    )


def replica_load_options() -> list[ExecutableOption]:
    """The loader options every read of routing rows as replicas passes."""
    return [with_expression(RoutingRow.last_transition_at, last_transition_at_subquery())]


@dataclass
class ModelReplicaSearcher(Searcher[RoutingRow, ModelReplicaData]):
    """Routing rows read as replicas, with the last transition time from the route history."""

    @override
    def build_select(self) -> sa.sql.Select[Any]:
        return sa.select(RoutingRow).options(*replica_load_options())

    @override
    def to_data(self, row: RoutingRow) -> ModelReplicaData:
        return ReplicaSearchableFields.own.to_data(row)


@dataclass
class RouteInfoSearcher(Searcher[RoutingRow, RouteInfo]):
    """Routing rows read as routes."""

    @override
    def build_select(self) -> sa.sql.Select[Any]:
        return sa.select(RoutingRow)

    @override
    def to_data(self, row: RoutingRow) -> RouteInfo:
        return ReplicaSearchableFields.own.to_route_info(row)


@dataclass
class RouteDataSearcher(Searcher[RoutingRow, RouteData]):
    """Routing rows read as the reconciler's route records."""

    @override
    def build_select(self) -> sa.sql.Select[Any]:
        return sa.select(RoutingRow)

    @override
    def to_data(self, row: RoutingRow) -> RouteData:
        return ReplicaSearchableFields.own.to_route_data(row)


@dataclass
class RoutingDataSearcher(Searcher[RoutingRow, RoutingData]):
    """Routing rows read as the legacy REST v1 route projection."""

    @override
    def build_select(self) -> sa.sql.Select[Any]:
        return sa.select(RoutingRow)

    @override
    def to_data(self, row: RoutingRow) -> RoutingData:
        return ReplicaSearchableFields.own.to_routing_data(row)
