"""Unit tests for reading and writing ``routings.error_data`` as RouteErrorData."""

from __future__ import annotations

import uuid
from datetime import UTC, datetime
from typing import Any

import pytest
import sqlalchemy as sa

from ai.backend.common.data.model_deployment.types import ReplicaFailureFixableBy
from ai.backend.manager.data.deployment.route_error import (
    ReplicaFailureData,
    ReplicaMissingResourceData,
    ReplicaWaitData,
    RouteErrorData,
)
from ai.backend.manager.models.routing.error_data import (
    read_route_error_data,
    write_route_error_data,
)
from ai.backend.manager.models.routing.updaters import ReplicaBatchUpdater
from ai.backend.manager.types import OptionalState

_OCCURRED_AT = datetime(2026, 12, 1, 9, 0, tzinfo=UTC)


class TestWriteRouteErrorData:
    def test_writes_failure_without_unset_fields(self) -> None:
        data = RouteErrorData(
            failure=ReplicaFailureData(
                phase="check-warming-up-routes",
                message="Route warming-up timed out waiting for healthy probe",
                occurred_at=_OCCURRED_AT,
                hints={"elapsed_seconds": "1805", "initial_delay_seconds": "1800"},
            )
        )

        assert write_route_error_data(data) == {
            "failure": {
                "phase": "check-warming-up-routes",
                "message": "Route warming-up timed out waiting for healthy probe",
                "occurred_at": "2026-12-01T09:00:00Z",
                "hints": {"elapsed_seconds": "1805", "initial_delay_seconds": "1800"},
            }
        }

    def test_writes_wait(self) -> None:
        data = RouteErrorData(
            wait=ReplicaWaitData(
                reason="No agent has enough resources",
                missing_resources=(
                    ReplicaMissingResourceData(slot_name="cuda.shares", requested="1"),
                ),
            )
        )

        assert write_route_error_data(data) == {
            "wait": {
                "reason": "No agent has enough resources",
                "missing_resources": [{"slot_name": "cuda.shares", "requested": "1"}],
            }
        }

    def test_writes_none_for_empty(self) -> None:
        assert write_route_error_data(RouteErrorData()) is None


class TestReadRouteErrorData:
    def test_round_trips_classified_failure(self) -> None:
        data = RouteErrorData(
            failure=ReplicaFailureData(
                phase="check-starting-routes",
                message="Session terminated",
                occurred_at=_OCCURRED_AT,
                code="engine-exited",
                fixable_by=ReplicaFailureFixableBy.USER,
                hints={"exit_code": "1"},
                log_tail="Exec format error",
            )
        )

        assert read_route_error_data(write_route_error_data(data)) == data

    @pytest.mark.parametrize(
        "value",
        [
            pytest.param(None, id="null"),
            pytest.param({}, id="empty"),
            pytest.param(
                {"type": "session_cancelled", "session_id": str(uuid.uuid4()), "errors": []},
                id="legacy-writer",
            ),
            pytest.param({"failure": {"phase": "x"}}, id="missing-required-fields"),
        ],
    )
    def test_reads_unknown_shape_as_empty(self, value: dict[str, Any] | None) -> None:
        assert read_route_error_data(value) == RouteErrorData()


class TestReplicaBatchUpdaterErrorData:
    def test_nop_leaves_column(self) -> None:
        updater = ReplicaBatchUpdater(replica_ids=[uuid.uuid4()])

        assert "error_data" not in updater.build_values()

    def test_writes_structure(self) -> None:
        data = RouteErrorData(wait=ReplicaWaitData(reason="waiting"))
        updater = ReplicaBatchUpdater(
            replica_ids=[uuid.uuid4()], error_data=OptionalState.update(data)
        )

        assert updater.build_values()["error_data"] == write_route_error_data(data)

    def test_empty_clears_column(self) -> None:
        updater = ReplicaBatchUpdater(
            replica_ids=[uuid.uuid4()], error_data=OptionalState.update(RouteErrorData())
        )

        value = updater.build_values()["error_data"]

        assert isinstance(value, sa.sql.elements.Null)
