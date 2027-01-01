"""Tests for RouteCoordinator history recording integration."""

from __future__ import annotations

from dataclasses import replace
from datetime import datetime
from typing import TYPE_CHECKING
from unittest.mock import AsyncMock, MagicMock
from uuid import uuid4

import pytest
from dateutil.tz import tzutc

from ai.backend.common.data.entity.deployment import DeploymentID
from ai.backend.common.data.entity.deployment_revision import DeploymentRevisionID
from ai.backend.common.data.entity.replica import ReplicaID
from ai.backend.common.data.model_deployment.types import ReplicaFailureFixableBy
from ai.backend.manager.data.deployment.route_error import ReplicaFailureData, RouteErrorData
from ai.backend.manager.data.deployment.types import (
    RouteData,
    RouteHandlerCategory,
    RouteHealthStatus,
    RouteStatus,
    RouteStatusTransitions,
    RouteTargetStatuses,
    RouteTrafficStatus,
    RouteTransitionTarget,
)
from ai.backend.manager.models.routing.updaters import ReplicaBatchUpdater
from ai.backend.manager.repositories.deployment.repository import DeploymentRepository
from ai.backend.manager.sokovan.deployment.route.coordinator import RouteCoordinator
from ai.backend.manager.sokovan.deployment.route.handlers.base import RouteHandler
from ai.backend.manager.sokovan.deployment.route.types import (
    RouteExecutionError,
    RouteExecutionResult,
    RouteLifecycleType,
)

if TYPE_CHECKING:
    from collections.abc import Generator


# ============================================================
# Fixtures for sample data
# ============================================================


@pytest.fixture
def sample_route_data() -> RouteData:
    """Sample RouteData for testing."""
    return RouteData(
        route_id=ReplicaID(uuid4()),
        deployment_id=DeploymentID(uuid4()),
        session_id=None,
        status=RouteStatus.PROVISIONING,
        health_status=RouteHealthStatus.NOT_CHECKED,
        traffic_ratio=1.0,
        created_at=datetime.now(tzutc()),
        revision_id=DeploymentRevisionID(uuid4()),
        traffic_status=RouteTrafficStatus.INACTIVE,
        health_check=None,
        termination_grace_period=30.0,
    )


@pytest.fixture
def sample_route_execution_error(
    sample_route_data: RouteData,
) -> RouteExecutionError:
    """Sample RouteExecutionError for testing."""
    return RouteExecutionError(
        route_info=sample_route_data,
        reason="Test failure",
        error_detail="Detailed error message",
    )


# ============================================================
# Fixtures for mock dependencies
# ============================================================


@pytest.fixture
def mock_deployment_repository() -> AsyncMock:
    """Mock DeploymentRepository with minimal implementation."""
    mock = AsyncMock(spec=DeploymentRepository)
    mock.search_route_datas_with_last_history = AsyncMock(return_value=[])
    mock.update_route_status_bulk_with_history = AsyncMock(return_value=0)
    return mock


@pytest.fixture
def mock_valkey_schedule() -> AsyncMock:
    """Mock ValkeyScheduleClient."""
    return AsyncMock()


@pytest.fixture
def mock_event_producer() -> AsyncMock:
    """Mock EventProducer."""
    return AsyncMock()


@pytest.fixture
def mock_lock_factory() -> MagicMock:
    """Mock DistributedLockFactory that returns async context manager."""
    mock = MagicMock()
    mock.return_value.__aenter__ = AsyncMock()
    mock.return_value.__aexit__ = AsyncMock()
    return mock


@pytest.fixture
def mock_config_provider() -> MagicMock:
    """Mock ManagerConfigProvider."""
    mock = MagicMock()
    mock.config.manager.session_schedule_lock_lifetime = 30.0
    return mock


@pytest.fixture
def mock_scheduling_controller() -> MagicMock:
    """Mock SchedulingController."""
    return MagicMock()


@pytest.fixture
def mock_client_pool() -> MagicMock:
    """Mock ClientPool."""
    return MagicMock()


@pytest.fixture
def mock_service_discovery() -> MagicMock:
    """Mock ServiceDiscovery."""
    return MagicMock()


# ============================================================
# Fixtures for mock handlers with different scenarios
# ============================================================


@pytest.fixture
def mock_handler_with_success(
    sample_route_data: RouteData,
) -> MagicMock:
    """Handler that returns success result."""
    mock = MagicMock(spec=RouteHandler)
    mock.name = MagicMock(return_value="provisioning")
    mock.category = MagicMock(return_value=RouteHandlerCategory.LIFECYCLE)
    mock.lock_id = None
    mock.target_statuses = MagicMock(
        return_value=RouteTargetStatuses(
            lifecycle=[RouteStatus.PROVISIONING],
            health=list(RouteHealthStatus),
        )
    )
    mock.status_transitions = MagicMock(
        return_value=RouteStatusTransitions(
            success=RouteTransitionTarget(
                status=RouteStatus.RUNNING,
                health_status=RouteHealthStatus.NOT_CHECKED,
            ),
            failure=RouteTransitionTarget(status=RouteStatus.FAILED_TO_START),
        )
    )
    mock.execute = AsyncMock(
        return_value=RouteExecutionResult(
            successes=[sample_route_data],
            errors=[],
            stale=[],
        )
    )
    mock.post_process = AsyncMock()
    return mock


@pytest.fixture
def mock_handler_with_failure(
    sample_route_execution_error: RouteExecutionError,
) -> MagicMock:
    """Handler that returns failure result."""
    mock = MagicMock(spec=RouteHandler)
    mock.name = MagicMock(return_value="provisioning")
    mock.category = MagicMock(return_value=RouteHandlerCategory.LIFECYCLE)
    mock.lock_id = None
    mock.target_statuses = MagicMock(
        return_value=RouteTargetStatuses(
            lifecycle=[RouteStatus.PROVISIONING],
            health=list(RouteHealthStatus),
        )
    )
    mock.status_transitions = MagicMock(
        return_value=RouteStatusTransitions(
            success=RouteTransitionTarget(
                status=RouteStatus.RUNNING,
                health_status=RouteHealthStatus.NOT_CHECKED,
            ),
            failure=RouteTransitionTarget(status=RouteStatus.FAILED_TO_START),
        )
    )
    mock.execute = AsyncMock(
        return_value=RouteExecutionResult(
            successes=[],
            errors=[sample_route_execution_error],
            stale=[],
        )
    )
    mock.post_process = AsyncMock()
    return mock


@pytest.fixture
def mock_handler_with_stale(
    sample_route_data: RouteData,
) -> MagicMock:
    """Handler that returns stale result."""
    mock = MagicMock(spec=RouteHandler)
    mock.name = MagicMock(return_value="health_check")
    mock.category = MagicMock(return_value=RouteHandlerCategory.HEALTH)
    mock.lock_id = None
    mock.target_statuses = MagicMock(
        return_value=RouteTargetStatuses(
            lifecycle=[RouteStatus.RUNNING],
            health=[
                RouteHealthStatus.NOT_CHECKED,
                RouteHealthStatus.HEALTHY,
                RouteHealthStatus.UNHEALTHY,
                RouteHealthStatus.DEGRADED,
            ],
        )
    )
    mock.status_transitions = MagicMock(
        return_value=RouteStatusTransitions(
            success=RouteTransitionTarget(health_status=RouteHealthStatus.HEALTHY),
            failure=RouteTransitionTarget(health_status=RouteHealthStatus.UNHEALTHY),
            stale=RouteTransitionTarget(health_status=RouteHealthStatus.DEGRADED),
        )
    )
    mock.execute = AsyncMock(
        return_value=RouteExecutionResult(
            successes=[],
            errors=[],
            stale=[sample_route_data],
        )
    )
    mock.post_process = AsyncMock()
    return mock


@pytest.fixture
def mock_handler_with_empty_result() -> MagicMock:
    """Handler that returns empty result."""
    mock = MagicMock(spec=RouteHandler)
    mock.name = MagicMock(return_value="provisioning")
    mock.category = MagicMock(return_value=RouteHandlerCategory.LIFECYCLE)
    mock.lock_id = None
    mock.target_statuses = MagicMock(
        return_value=RouteTargetStatuses(
            lifecycle=[RouteStatus.PROVISIONING],
            health=list(RouteHealthStatus),
        )
    )
    mock.status_transitions = MagicMock(
        return_value=RouteStatusTransitions(
            success=RouteTransitionTarget(
                status=RouteStatus.RUNNING,
                health_status=RouteHealthStatus.NOT_CHECKED,
            ),
            failure=RouteTransitionTarget(status=RouteStatus.FAILED_TO_START),
        )
    )
    mock.execute = AsyncMock(return_value=RouteExecutionResult())
    mock.post_process = AsyncMock()
    return mock


# ============================================================
# Fixtures for coordinator scenarios
# ============================================================


@pytest.fixture
def coordinator_with_provisioning_routes(
    mock_valkey_schedule: AsyncMock,
    mock_deployment_repository: AsyncMock,
    mock_event_producer: AsyncMock,
    mock_lock_factory: MagicMock,
    mock_config_provider: MagicMock,
    mock_scheduling_controller: MagicMock,
    mock_client_pool: MagicMock,
    mock_service_discovery: MagicMock,
    sample_route_data: RouteData,
) -> Generator[RouteCoordinator]:
    """Coordinator with PROVISIONING routes available."""
    mock_deployment_repository.search_route_datas_with_last_history = AsyncMock(
        return_value=[sample_route_data]
    )

    coordinator = RouteCoordinator(
        valkey_schedule=mock_valkey_schedule,
        deployment_repository=mock_deployment_repository,
        event_producer=mock_event_producer,
        lock_factory=mock_lock_factory,
        config_provider=mock_config_provider,
        scheduling_controller=mock_scheduling_controller,
        client_pool=mock_client_pool,
        service_discovery=mock_service_discovery,
        appproxy_client_pool=MagicMock(),
    )
    yield coordinator


@pytest.fixture
def coordinator_without_routes(
    mock_valkey_schedule: AsyncMock,
    mock_deployment_repository: AsyncMock,
    mock_event_producer: AsyncMock,
    mock_lock_factory: MagicMock,
    mock_config_provider: MagicMock,
    mock_scheduling_controller: MagicMock,
    mock_client_pool: MagicMock,
    mock_service_discovery: MagicMock,
) -> Generator[RouteCoordinator]:
    """Coordinator with no routes available."""
    mock_deployment_repository.search_route_datas_with_last_history = AsyncMock(return_value=[])

    coordinator = RouteCoordinator(
        valkey_schedule=mock_valkey_schedule,
        deployment_repository=mock_deployment_repository,
        event_producer=mock_event_producer,
        lock_factory=mock_lock_factory,
        config_provider=mock_config_provider,
        scheduling_controller=mock_scheduling_controller,
        client_pool=mock_client_pool,
        service_discovery=mock_service_discovery,
        appproxy_client_pool=MagicMock(),
    )
    yield coordinator


# ============================================================
# Test cases for process_route_lifecycle
# ============================================================


class TestProcessRouteLifecycle:
    """Tests for process_route_lifecycle public method."""

    async def test_records_history_on_success(
        self,
        coordinator_with_provisioning_routes: RouteCoordinator,
        mock_deployment_repository: AsyncMock,
        mock_handler_with_success: MagicMock,
    ) -> None:
        """History is recorded when handler returns success."""
        coordinator_with_provisioning_routes._route_handlers = {
            RouteLifecycleType.PROVISIONING: mock_handler_with_success
        }

        await coordinator_with_provisioning_routes.process_route_lifecycle(
            RouteLifecycleType.PROVISIONING
        )

        mock_deployment_repository.update_route_status_bulk_with_history.assert_called_once()

    async def test_records_history_on_failure(
        self,
        coordinator_with_provisioning_routes: RouteCoordinator,
        mock_deployment_repository: AsyncMock,
        mock_handler_with_failure: MagicMock,
    ) -> None:
        """History is recorded when handler returns failure."""
        coordinator_with_provisioning_routes._route_handlers = {
            RouteLifecycleType.PROVISIONING: mock_handler_with_failure
        }

        await coordinator_with_provisioning_routes.process_route_lifecycle(
            RouteLifecycleType.PROVISIONING
        )

        mock_deployment_repository.update_route_status_bulk_with_history.assert_called_once()

    async def test_records_history_on_stale(
        self,
        coordinator_with_provisioning_routes: RouteCoordinator,
        mock_deployment_repository: AsyncMock,
        mock_handler_with_stale: MagicMock,
    ) -> None:
        """History is recorded when handler returns stale routes."""
        coordinator_with_provisioning_routes._route_handlers = {
            RouteLifecycleType.HEALTH_CHECK: mock_handler_with_stale
        }
        # Update repository mock to return routes for HEALTHY status
        mock_deployment_repository.search_route_datas_with_last_history = AsyncMock(
            return_value=[
                RouteData(
                    route_id=ReplicaID(uuid4()),
                    deployment_id=DeploymentID(uuid4()),
                    session_id=None,
                    status=RouteStatus.RUNNING,
                    health_status=RouteHealthStatus.HEALTHY,
                    traffic_ratio=1.0,
                    created_at=datetime.now(tzutc()),
                    revision_id=DeploymentRevisionID(uuid4()),
                    traffic_status=RouteTrafficStatus.ACTIVE,
                    health_check=None,
                    termination_grace_period=30.0,
                )
            ]
        )

        await coordinator_with_provisioning_routes.process_route_lifecycle(
            RouteLifecycleType.HEALTH_CHECK
        )

        mock_deployment_repository.update_route_status_bulk_with_history.assert_called_once()

    async def test_skips_history_when_no_routes(
        self,
        coordinator_without_routes: RouteCoordinator,
        mock_deployment_repository: AsyncMock,
    ) -> None:
        """History is not recorded when no routes to process."""
        await coordinator_without_routes.process_route_lifecycle(RouteLifecycleType.PROVISIONING)

        mock_deployment_repository.update_route_status_bulk_with_history.assert_not_called()

    async def test_skips_history_when_handler_returns_empty(
        self,
        coordinator_with_provisioning_routes: RouteCoordinator,
        mock_deployment_repository: AsyncMock,
        mock_handler_with_empty_result: MagicMock,
    ) -> None:
        """History is not recorded when handler returns empty result."""
        coordinator_with_provisioning_routes._route_handlers = {
            RouteLifecycleType.PROVISIONING: mock_handler_with_empty_result
        }

        await coordinator_with_provisioning_routes.process_route_lifecycle(
            RouteLifecycleType.PROVISIONING
        )

        mock_deployment_repository.update_route_status_bulk_with_history.assert_not_called()


# ============================================================
# Test cases for failure recording in error_data
# ============================================================


@pytest.fixture
def db_now() -> datetime:
    return datetime(2026, 12, 1, 9, 0, tzinfo=tzutc())


@pytest.fixture
def coordinator_recording_failures(
    coordinator_with_provisioning_routes: RouteCoordinator,
    mock_deployment_repository: AsyncMock,
    db_now: datetime,
) -> RouteCoordinator:
    mock_deployment_repository.get_db_now = AsyncMock(return_value=db_now)
    return coordinator_with_provisioning_routes


def _written_updaters(mock_deployment_repository: AsyncMock) -> list[ReplicaBatchUpdater]:
    batch_updaters, _histories = (
        mock_deployment_repository.update_route_status_bulk_with_history.call_args.args
    )
    return list(batch_updaters)


class TestFailureRecording:
    """A failure transition that stops the route records ``error_data.failure``."""

    async def test_records_failure_when_route_stops(
        self,
        coordinator_recording_failures: RouteCoordinator,
        mock_deployment_repository: AsyncMock,
        mock_handler_with_failure: MagicMock,
        sample_route_data: RouteData,
        db_now: datetime,
    ) -> None:
        coordinator_recording_failures._route_handlers = {
            RouteLifecycleType.PROVISIONING: mock_handler_with_failure
        }

        await coordinator_recording_failures.process_route_lifecycle(
            RouteLifecycleType.PROVISIONING
        )

        (updater,) = _written_updaters(mock_deployment_repository)
        assert list(updater.replica_ids) == [sample_route_data.route_id]
        assert updater.error_data.value() == RouteErrorData(
            failure=ReplicaFailureData(
                phase="provisioning",
                message="Test failure",
                occurred_at=db_now,
                hints={"detail": "Detailed error message"},
            )
        )

    async def test_records_given_hints_and_classification(
        self,
        coordinator_recording_failures: RouteCoordinator,
        mock_deployment_repository: AsyncMock,
        mock_handler_with_failure: MagicMock,
        sample_route_data: RouteData,
        db_now: datetime,
    ) -> None:
        mock_handler_with_failure.execute = AsyncMock(
            return_value=RouteExecutionResult(
                errors=[
                    RouteExecutionError(
                        route_info=sample_route_data,
                        reason="Route warming-up timed out waiting for healthy probe",
                        error_detail="Elapsed 1805s exceeds initial_delay 1800.0s",
                        error_code="health-check-timeout",
                        fixable_by=ReplicaFailureFixableBy.USER,
                        hints={"elapsed_seconds": "1805", "initial_delay_seconds": "1800"},
                        log_tail="CUDA out of memory",
                    )
                ]
            )
        )
        coordinator_recording_failures._route_handlers = {
            RouteLifecycleType.PROVISIONING: mock_handler_with_failure
        }

        await coordinator_recording_failures.process_route_lifecycle(
            RouteLifecycleType.PROVISIONING
        )

        (updater,) = _written_updaters(mock_deployment_repository)
        assert updater.error_data.value() == RouteErrorData(
            failure=ReplicaFailureData(
                phase="provisioning",
                message="Route warming-up timed out waiting for healthy probe",
                occurred_at=db_now,
                code="health-check-timeout",
                fixable_by=ReplicaFailureFixableBy.USER,
                hints={"elapsed_seconds": "1805", "initial_delay_seconds": "1800"},
                log_tail="CUDA out of memory",
            )
        )

    async def test_writes_one_updater_per_failed_route(
        self,
        coordinator_recording_failures: RouteCoordinator,
        mock_deployment_repository: AsyncMock,
        mock_handler_with_failure: MagicMock,
        sample_route_data: RouteData,
    ) -> None:
        other_route = replace(sample_route_data, route_id=ReplicaID(uuid4()))
        mock_handler_with_failure.execute = AsyncMock(
            return_value=RouteExecutionResult(
                errors=[
                    RouteExecutionError(route_info=route, reason="failed", error_detail="")
                    for route in (sample_route_data, other_route)
                ]
            )
        )
        coordinator_recording_failures._route_handlers = {
            RouteLifecycleType.PROVISIONING: mock_handler_with_failure
        }

        await coordinator_recording_failures.process_route_lifecycle(
            RouteLifecycleType.PROVISIONING
        )

        updaters = _written_updaters(mock_deployment_repository)
        assert [list(u.replica_ids) for u in updaters] == [
            [sample_route_data.route_id],
            [other_route.route_id],
        ]
        for updater in updaters:
            failure = updater.error_data.value().failure
            assert failure is not None
            assert failure.hints is None

    async def test_skips_failure_record_when_route_keeps_running(
        self,
        coordinator_recording_failures: RouteCoordinator,
        mock_deployment_repository: AsyncMock,
        mock_handler_with_stale: MagicMock,
        sample_route_data: RouteData,
    ) -> None:
        """A health check failure changes only the health status: nothing is recorded."""
        running_route = replace(sample_route_data, status=RouteStatus.RUNNING)
        mock_handler_with_stale.execute = AsyncMock(
            return_value=RouteExecutionResult(
                errors=[
                    RouteExecutionError(
                        route_info=running_route, reason="unhealthy", error_detail=""
                    )
                ]
            )
        )
        mock_deployment_repository.search_route_datas_with_last_history = AsyncMock(
            return_value=[running_route]
        )
        coordinator_recording_failures._route_handlers = {
            RouteLifecycleType.HEALTH_CHECK: mock_handler_with_stale
        }

        await coordinator_recording_failures.process_route_lifecycle(
            RouteLifecycleType.HEALTH_CHECK
        )

        (updater,) = _written_updaters(mock_deployment_repository)
        assert updater.error_data.optional_value() is None
        mock_deployment_repository.get_db_now.assert_not_called()
