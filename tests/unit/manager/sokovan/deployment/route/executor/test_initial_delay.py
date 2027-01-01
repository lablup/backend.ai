"""Tests for ReplicaProbeTarget registration and initial_delay behavior."""

from __future__ import annotations

from dataclasses import replace
from datetime import datetime
from unittest.mock import AsyncMock
from uuid import uuid4

import pytest
from dateutil.tz import tzutc

from ai.backend.common.clients.valkey_client.valkey_schedule.types import (
    ReplicaProbeTarget,
)
from ai.backend.common.config import ModelHealthCheck
from ai.backend.common.data.entity.deployment import DeploymentID
from ai.backend.common.data.entity.deployment_revision import DeploymentRevisionID
from ai.backend.common.data.entity.replica import ReplicaID
from ai.backend.common.types import SessionId
from ai.backend.manager.data.deployment.types import (
    RouteData,
    RouteHealthStatus,
    RouteStatus,
    RouteSubStatus,
    RouteTrafficStatus,
)
from ai.backend.manager.repositories.deployment.types.endpoint import RouteSessionKernelInfo
from ai.backend.manager.sokovan.deployment.route.executor import RouteExecutor
from ai.backend.manager.sokovan.deployment.route.recorder.context import RouteRecorderContext


def _make_route(
    created_at_ts: int = 1000,
    session_id: SessionId | None = None,
    health_check: ModelHealthCheck | None = None,
) -> RouteData:
    return RouteData(
        route_id=ReplicaID(uuid4()),
        deployment_id=DeploymentID(uuid4()),
        session_id=session_id or SessionId(uuid4()),
        status=RouteStatus.RUNNING,
        health_status=RouteHealthStatus.NOT_CHECKED,
        traffic_ratio=1.0,
        created_at=datetime.fromtimestamp(created_at_ts, tz=tzutc()),
        revision_id=DeploymentRevisionID(uuid4()),
        traffic_status=RouteTrafficStatus.INACTIVE,
        health_check=health_check,
        termination_grace_period=30.0,
        replica_host="10.0.0.1",
        replica_port=8000,
    )


# =============================================================================
# _register_route_probe_targets
# =============================================================================


class TestRegisterReplicaProbeTargets:
    """Tests for _register_route_probe_targets."""

    async def test_registers_probe_target_with_health_config(
        self,
        route_executor: RouteExecutor,
        mock_valkey_schedule: AsyncMock,
    ) -> None:
        """health_path comes from route.health_check when present."""
        route = _make_route(
            health_check=ModelHealthCheck(enable=True, path="/healthz", initial_delay=60.0)
        )
        replica_id = ReplicaID(route.route_id)

        await route_executor._register_route_probe_targets(
            [route],
            {replica_id: RouteSessionKernelInfo(replica_host="10.0.0.2", replica_port=9000)},
        )

        call_args = mock_valkey_schedule.register_route_probe_targets_batch.call_args
        targets: list[ReplicaProbeTarget] = call_args[0][0]
        assert len(targets) == 1
        assert targets[0].replica_id == replica_id
        assert targets[0].health_path == "/healthz"
        assert targets[0].inference_port == 9000
        assert targets[0].replica_host == "10.0.0.2"

    async def test_skips_route_without_health_check(
        self,
        route_executor: RouteExecutor,
        mock_valkey_schedule: AsyncMock,
    ) -> None:
        """Route with health_check=None is not registered."""
        route = _make_route(health_check=None)
        replica_id = ReplicaID(route.route_id)

        await route_executor._register_route_probe_targets(
            [route],
            {replica_id: RouteSessionKernelInfo(replica_host="10.0.0.1", replica_port=8000)},
        )

        mock_valkey_schedule.register_route_probe_targets_batch.assert_not_awaited()

    async def test_registers_multiple_routes(
        self,
        route_executor: RouteExecutor,
        mock_valkey_schedule: AsyncMock,
    ) -> None:
        """Multiple routes with health_check produce multiple ReplicaProbeTarget entries."""
        health_check = ModelHealthCheck(enable=True, path="/health", initial_delay=60.0)
        routes = [_make_route(health_check=health_check) for _ in range(3)]
        replica_infos = {
            ReplicaID(r.route_id): RouteSessionKernelInfo(
                replica_host="10.0.0.1", replica_port=8000 + i
            )
            for i, r in enumerate(routes)
        }

        await route_executor._register_route_probe_targets(routes, replica_infos)

        call_args = mock_valkey_schedule.register_route_probe_targets_batch.call_args
        targets: list[ReplicaProbeTarget] = call_args[0][0]
        assert len(targets) == 3


class TestSyncReplicaProbeTargets:
    """Tests for sync_route_probe_targets."""

    async def test_syncs_routes_with_replica_info(
        self,
        route_executor: RouteExecutor,
        mock_valkey_schedule: AsyncMock,
    ) -> None:
        """Routes with health_check, replica_host and replica_port are synced."""
        route = _make_route(
            health_check=ModelHealthCheck(enable=True, path="/health", initial_delay=60.0)
        )

        with RouteRecorderContext.scope("test", entity_ids=[route.route_id]):
            result = await route_executor.sync_route_probe_targets([route])

        mock_valkey_schedule.register_route_probe_targets_batch.assert_awaited_once()
        assert result.successes == []
        assert result.errors == []

    async def test_skips_routes_without_health_check_or_replica_info(
        self,
        route_executor: RouteExecutor,
        mock_valkey_schedule: AsyncMock,
    ) -> None:
        """Routes missing health_check or replica info are silently skipped."""
        route = _make_route(
            health_check=ModelHealthCheck(enable=True, path="/health", initial_delay=60.0)
        )
        route_no_health_check = _make_route(health_check=None)
        route_no_replica = RouteData(
            route_id=ReplicaID(uuid4()),
            deployment_id=DeploymentID(uuid4()),
            session_id=SessionId(uuid4()),
            status=RouteStatus.RUNNING,
            health_status=RouteHealthStatus.NOT_CHECKED,
            traffic_ratio=1.0,
            created_at=datetime.fromtimestamp(1000, tz=tzutc()),
            revision_id=DeploymentRevisionID(uuid4()),
            traffic_status=RouteTrafficStatus.INACTIVE,
            health_check=ModelHealthCheck(enable=True, path="/health", initial_delay=60.0),
            termination_grace_period=30.0,
            replica_host=None,
            replica_port=None,
        )

        with RouteRecorderContext.scope(
            "test",
            entity_ids=[route.route_id, route_no_health_check.route_id, route_no_replica.route_id],
        ):
            await route_executor.sync_route_probe_targets([
                route,
                route_no_health_check,
                route_no_replica,
            ])

        call_args = mock_valkey_schedule.register_route_probe_targets_batch.call_args
        targets: list[ReplicaProbeTarget] = call_args[0][0]
        assert len(targets) == 1
        assert targets[0].replica_id == ReplicaID(route.route_id)

    async def test_all_routes_missing_replica_info_returns_empty(
        self,
        route_executor: RouteExecutor,
        mock_valkey_schedule: AsyncMock,
    ) -> None:
        """No routes with replica info → no Valkey call, empty result."""
        route_no_info = RouteData(
            route_id=ReplicaID(uuid4()),
            deployment_id=DeploymentID(uuid4()),
            session_id=SessionId(uuid4()),
            status=RouteStatus.RUNNING,
            health_status=RouteHealthStatus.NOT_CHECKED,
            traffic_ratio=1.0,
            created_at=datetime.fromtimestamp(1000, tz=tzutc()),
            revision_id=DeploymentRevisionID(uuid4()),
            traffic_status=RouteTrafficStatus.INACTIVE,
            health_check=None,
            termination_grace_period=30.0,
            replica_host=None,
            replica_port=None,
        )

        result = await route_executor.sync_route_probe_targets([route_no_info])

        mock_valkey_schedule.register_route_probe_targets_batch.assert_not_awaited()
        assert result.successes == []
        assert result.errors == []


# =============================================================================
# check_warming_up_health
# =============================================================================


@pytest.fixture
def warming_up_route() -> RouteData:
    return replace(
        _make_route(
            health_check=ModelHealthCheck(enable=True, path="/health", initial_delay=1800.0)
        ),
        status=RouteStatus.PROVISIONING,
        sub_status=RouteSubStatus.WARMING_UP,
        last_transition_at=datetime.fromtimestamp(1000, tz=tzutc()),
    )


class TestCheckWarmingUpHealth:
    """Tests for the warming-up timeout of check_warming_up_health."""

    async def test_timeout_reports_elapsed_and_initial_delay_as_hints(
        self,
        route_executor: RouteExecutor,
        mock_deployment_repo: AsyncMock,
        warming_up_route: RouteData,
    ) -> None:
        mock_deployment_repo.get_db_now = AsyncMock(
            return_value=datetime.fromtimestamp(1000 + 1805, tz=tzutc())
        )

        result = await route_executor.check_warming_up_health([warming_up_route])

        (error,) = result.errors
        assert error.reason == "Route warming-up timed out waiting for healthy probe"
        assert error.hints == {"elapsed_seconds": "1805", "initial_delay_seconds": "1800"}

    async def test_within_initial_delay_reports_nothing(
        self,
        route_executor: RouteExecutor,
        mock_deployment_repo: AsyncMock,
        warming_up_route: RouteData,
    ) -> None:
        mock_deployment_repo.get_db_now = AsyncMock(
            return_value=datetime.fromtimestamp(1000 + 60, tz=tzutc())
        )

        result = await route_executor.check_warming_up_health([warming_up_route])

        assert result.errors == []
        assert result.successes == []
