"""Update specs for the routings table."""

from __future__ import annotations

from collections.abc import Sequence
from dataclasses import dataclass, field
from typing import Any, override
from uuid import UUID

import sqlalchemy as sa
from sqlalchemy.orm import InstrumentedAttribute

from ai.backend.common.data.entity.replica import ReplicaID
from ai.backend.common.data.filter_specs import UUIDInMatchSpec
from ai.backend.manager.data.deployment.route_error import RouteErrorData
from ai.backend.manager.data.deployment.types import (
    RouteHealthStatus,
    RouteStatus,
    RouteSubStatus,
    RouteTrafficStatus,
)
from ai.backend.manager.data.model_serving.types import RoutingData
from ai.backend.manager.models.clauses import QueryCondition
from ai.backend.manager.models.routing.error_data import write_route_error_data
from ai.backend.manager.models.routing.row import RoutingRow
from ai.backend.manager.models.routing.searchable_fields import ReplicaSearchableFields
from ai.backend.manager.models.specs.types import IntegrityErrorCheck
from ai.backend.manager.models.specs.updater import DataBatchUpdater, DataUpdater
from ai.backend.manager.types import OptionalState, TriState


@dataclass
class ReplicaUpdater(DataUpdater[RoutingRow, RoutingData]):
    """Edits one replica: its statuses, the session behind it, its share of the
    traffic and the revision it serves."""

    replica_id: ReplicaID
    status: OptionalState[RouteStatus] = field(default_factory=OptionalState[RouteStatus].nop)
    traffic_status: OptionalState[RouteTrafficStatus] = field(
        default_factory=OptionalState[RouteTrafficStatus].nop
    )
    session: OptionalState[UUID] = field(default_factory=OptionalState[UUID].nop)
    traffic_ratio: OptionalState[float] = field(default_factory=OptionalState[float].nop)
    revision: OptionalState[UUID] = field(default_factory=OptionalState[UUID].nop)
    error_data: OptionalState[dict[str, Any]] = field(
        default_factory=OptionalState[dict[str, Any]].nop
    )

    @property
    @override
    def row_class(self) -> type[RoutingRow]:
        return RoutingRow

    @override
    def target_id_column(self) -> InstrumentedAttribute[Any]:
        return RoutingRow.id

    @override
    def target_id_value(self) -> ReplicaID:
        return self.replica_id

    @property
    @override
    def integrity_error_checks(self) -> Sequence[IntegrityErrorCheck]:
        return ()

    @override
    def build_values(self) -> dict[str, Any]:
        to_update: dict[str, Any] = {}
        self.status.update_dict(to_update, "status")
        self.traffic_status.update_dict(to_update, "traffic_status")
        self.session.update_dict(to_update, "session")
        self.traffic_ratio.update_dict(to_update, "traffic_ratio")
        self.revision.update_dict(to_update, "revision")
        self.error_data.update_dict(to_update, "error_data")
        return to_update

    @override
    def to_data(self, row: RoutingRow) -> RoutingData:
        return ReplicaSearchableFields.own.to_routing_data(row)


@dataclass
class ReplicaBatchUpdater(DataBatchUpdater[RoutingRow, RoutingData]):
    """Moves every named replica to the same statuses.

    ``sub_status`` is a :class:`TriState` because a replica leaving the
    PROVISIONING stage clears it explicitly. ``error_data`` replaces the whole column;
    an empty :class:`RouteErrorData` clears it.
    """

    replica_ids: Sequence[UUID]
    status: OptionalState[RouteStatus] = field(default_factory=OptionalState.nop)
    health_status: OptionalState[RouteHealthStatus] = field(default_factory=OptionalState.nop)
    traffic_status: OptionalState[RouteTrafficStatus] = field(default_factory=OptionalState.nop)
    sub_status: TriState[RouteSubStatus] = field(default_factory=TriState.nop)
    error_data: OptionalState[RouteErrorData] = field(default_factory=OptionalState.nop)

    @property
    @override
    def row_class(self) -> type[RoutingRow]:
        return RoutingRow

    @override
    def conditions(self) -> list[QueryCondition]:
        return [
            ReplicaSearchableFields.own.field_id.filter.in_(
                UUIDInMatchSpec(values=list(self.replica_ids), negated=False)
            )
        ]

    @property
    @override
    def integrity_error_checks(self) -> Sequence[IntegrityErrorCheck]:
        return ()

    @override
    def build_values(self) -> dict[str, Any]:
        values: dict[str, Any] = {}
        self.status.update_dict(values, "status")
        self.health_status.update_dict(values, "health_status")
        self.traffic_status.update_dict(values, "traffic_status")
        self.sub_status.update_dict(values, "sub_status")
        if (error_data := self.error_data.optional_value()) is not None:
            values["error_data"] = write_route_error_data(error_data) or sa.null()
        return values

    @override
    def to_data(self, row: RoutingRow) -> RoutingData:
        return ReplicaSearchableFields.own.to_routing_data(row)
