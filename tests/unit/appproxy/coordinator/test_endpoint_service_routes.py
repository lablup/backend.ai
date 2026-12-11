"""Unit tests for EndpointService.register_routes_bulk / unregister_routes_bulk.

These exercise the service-layer fan-out: the repository owns the DB
write, and the service then propagates to workers via
``CircuitManager.update_circuit_routes_bulk``. Worker propagation
failures must surface as ``success=False`` so the long-cycle sync can
converge state on the next pass.
"""

from __future__ import annotations

from collections.abc import Awaitable, Callable, Sequence
from dataclasses import dataclass
from ipaddress import ip_network
from typing import cast
from unittest.mock import AsyncMock, MagicMock
from uuid import UUID, uuid4

import pytest

from ai.backend.appproxy.coordinator.config import AllowedTargetsConfig
from ai.backend.appproxy.coordinator.repositories.endpoint import (
    EndpointRepository,
    RegisteredRouteSet,
    UnregisteredRouteSet,
    UpdatedRouteSet,
)
from ai.backend.appproxy.coordinator.services.endpoint import EndpointService
from ai.backend.appproxy.coordinator.types import CircuitManager
from ai.backend.common.data.entity.deployment import DeploymentID
from ai.backend.common.dto.appproxy_coordinator.v2.endpoint.types import (
    RegisteredRoutesItem,
    RegisterRoutesItem,
    RouteEntry,
    UnregisterRoutesItem,
    UpdatedRoutesItem,
    UpdateRoutesItem,
)


def _route_entry() -> RouteEntry:
    return RouteEntry(
        session_id=uuid4(),
        route_id=uuid4(),
        kernel_host="10.0.0.1",
        kernel_port=8000,
    )


def _make_circuit(endpoint_id: UUID) -> MagicMock:
    circuit = MagicMock()
    circuit.endpoint_id = endpoint_id
    return circuit


class TestRegisterRoutesBulk:
    """Tests for EndpointService.register_routes_bulk."""

    async def test_empty_input_is_noop(self) -> None:
        """No items → no repo / circuit-manager calls and an empty result."""
        repo = AsyncMock(spec=EndpointRepository)
        circuit_manager = AsyncMock(spec=CircuitManager)
        service = EndpointService(
            cast(EndpointRepository, repo),
            cast(CircuitManager, circuit_manager),
            AllowedTargetsConfig(networks=[], port_range=None),
        )

        result = await service.register_routes_bulk([])

        assert result == []
        repo.register_routes.assert_not_awaited()
        circuit_manager.update_circuit_routes_bulk.assert_not_awaited()

    async def test_success_path_propagates_and_reports(self) -> None:
        """Repo result is forwarded to circuit_manager and reflected in the response."""
        endpoint_id = DeploymentID(uuid4())
        new_route = _route_entry()
        circuit = _make_circuit(UUID(str(endpoint_id)))
        repo = AsyncMock(spec=EndpointRepository)
        repo.register_routes = AsyncMock(
            return_value=[
                RegisteredRouteSet(
                    deployment_id=endpoint_id,
                    success=True,
                    error=None,
                    circuit=circuit,
                    old_routes=[],
                    registered_route_ids=[new_route.route_id],
                    already_registered_route_ids=[],
                )
            ]
        )
        circuit_manager = AsyncMock(spec=CircuitManager)
        service = EndpointService(
            cast(EndpointRepository, repo),
            cast(CircuitManager, circuit_manager),
            AllowedTargetsConfig(networks=[], port_range=None),
        )

        result = await service.register_routes_bulk([
            RegisterRoutesItem(deployment_id=endpoint_id, routes=[new_route])
        ])

        assert len(result) == 1
        assert result[0].success is True
        assert result[0].registered_route_ids == [new_route.route_id]
        assert result[0].already_registered_route_ids == []
        repo.register_routes.assert_awaited_once()
        circuit_manager.update_circuit_routes_bulk.assert_awaited_once()

    async def test_repo_exception_marks_every_input_failed(self) -> None:
        """A repo-level error fails the whole batch (per request) and reports each entry."""
        endpoint_id = DeploymentID(uuid4())
        repo = AsyncMock(spec=EndpointRepository)
        repo.register_routes = AsyncMock(side_effect=RuntimeError("db down"))
        circuit_manager = AsyncMock(spec=CircuitManager)
        service = EndpointService(
            cast(EndpointRepository, repo),
            cast(CircuitManager, circuit_manager),
            AllowedTargetsConfig(networks=[], port_range=None),
        )

        result = await service.register_routes_bulk([
            RegisterRoutesItem(deployment_id=endpoint_id, routes=[_route_entry()])
        ])

        assert len(result) == 1
        assert result[0].success is False
        assert "db down" in (result[0].error or "")
        circuit_manager.update_circuit_routes_bulk.assert_not_awaited()

    async def test_propagation_failure_surfaces_as_failed(self) -> None:
        """Worker propagation errors flip success → False so the next sync retries."""
        endpoint_id = DeploymentID(uuid4())
        circuit = _make_circuit(UUID(str(endpoint_id)))
        repo = AsyncMock(spec=EndpointRepository)
        repo.register_routes = AsyncMock(
            return_value=[
                RegisteredRouteSet(
                    deployment_id=endpoint_id,
                    success=True,
                    error=None,
                    circuit=circuit,
                    old_routes=[],
                    registered_route_ids=[uuid4()],
                    already_registered_route_ids=[],
                )
            ]
        )
        circuit_manager = AsyncMock(spec=CircuitManager)
        circuit_manager.update_circuit_routes_bulk = AsyncMock(
            side_effect=RuntimeError("traefik unreachable")
        )
        service = EndpointService(
            cast(EndpointRepository, repo),
            cast(CircuitManager, circuit_manager),
            AllowedTargetsConfig(networks=[], port_range=None),
        )

        result = await service.register_routes_bulk([
            RegisterRoutesItem(deployment_id=endpoint_id, routes=[_route_entry()])
        ])

        assert len(result) == 1
        assert result[0].success is False
        assert "traefik unreachable" in (result[0].error or "")

    async def test_partial_failure_does_not_propagate_failed_entry(self) -> None:
        """Per-entry failures from the repo are forwarded as-is and skipped by propagation."""
        good_id = DeploymentID(uuid4())
        bad_id = DeploymentID(uuid4())
        good_circuit = _make_circuit(UUID(str(good_id)))
        repo = AsyncMock(spec=EndpointRepository)
        repo.register_routes = AsyncMock(
            return_value=[
                RegisteredRouteSet(
                    deployment_id=good_id,
                    success=True,
                    error=None,
                    circuit=good_circuit,
                    old_routes=[],
                    registered_route_ids=[uuid4()],
                    already_registered_route_ids=[],
                ),
                RegisteredRouteSet(
                    deployment_id=bad_id,
                    success=False,
                    error="No circuit registered for this endpoint yet.",
                    circuit=None,
                    old_routes=[],
                    registered_route_ids=[],
                    already_registered_route_ids=[],
                ),
            ]
        )
        circuit_manager = AsyncMock(spec=CircuitManager)
        service = EndpointService(
            cast(EndpointRepository, repo),
            cast(CircuitManager, circuit_manager),
            AllowedTargetsConfig(networks=[], port_range=None),
        )

        result = await service.register_routes_bulk([
            RegisterRoutesItem(deployment_id=good_id, routes=[_route_entry()]),
            RegisterRoutesItem(deployment_id=bad_id, routes=[_route_entry()]),
        ])

        # Result preserves order and per-entry status.
        assert [r.success for r in result] == [True, False]
        # Only the good circuit is fanned out.
        update_args = circuit_manager.update_circuit_routes_bulk.await_args.args[0]
        assert [item.circuit for item in update_args] == [good_circuit]


class TestUnregisterRoutesBulk:
    """Tests for EndpointService.unregister_routes_bulk."""

    async def test_empty_input_is_noop(self) -> None:
        """No items → no repo / circuit-manager calls."""
        repo = AsyncMock(spec=EndpointRepository)
        circuit_manager = AsyncMock(spec=CircuitManager)
        service = EndpointService(
            cast(EndpointRepository, repo),
            cast(CircuitManager, circuit_manager),
            AllowedTargetsConfig(networks=[], port_range=None),
        )

        result = await service.unregister_routes_bulk([])

        assert result == []
        repo.unregister_routes.assert_not_awaited()
        circuit_manager.update_circuit_routes_bulk.assert_not_awaited()

    async def test_success_path_propagates_and_reports(self) -> None:
        """Repo result is forwarded to circuit_manager and reflected in the response."""
        endpoint_id = DeploymentID(uuid4())
        circuit = _make_circuit(UUID(str(endpoint_id)))
        dropped_id = uuid4()
        repo = AsyncMock(spec=EndpointRepository)
        repo.unregister_routes = AsyncMock(
            return_value=[
                UnregisteredRouteSet(
                    deployment_id=endpoint_id,
                    success=True,
                    error=None,
                    circuit=circuit,
                    old_routes=[],
                    unregistered_route_ids=[dropped_id],
                    already_absent_route_ids=[],
                )
            ]
        )
        circuit_manager = AsyncMock(spec=CircuitManager)
        service = EndpointService(
            cast(EndpointRepository, repo),
            cast(CircuitManager, circuit_manager),
            AllowedTargetsConfig(networks=[], port_range=None),
        )

        result = await service.unregister_routes_bulk([
            UnregisterRoutesItem(deployment_id=endpoint_id, route_ids=[dropped_id])
        ])

        assert len(result) == 1
        assert result[0].success is True
        assert result[0].unregistered_route_ids == [dropped_id]
        repo.unregister_routes.assert_awaited_once()
        circuit_manager.update_circuit_routes_bulk.assert_awaited_once()

    async def test_repo_exception_marks_every_input_failed(self) -> None:
        """A repo-level error reports each input entry as failed."""
        endpoint_id = DeploymentID(uuid4())
        repo = AsyncMock(spec=EndpointRepository)
        repo.unregister_routes = AsyncMock(side_effect=RuntimeError("db down"))
        circuit_manager = AsyncMock(spec=CircuitManager)
        service = EndpointService(
            cast(EndpointRepository, repo),
            cast(CircuitManager, circuit_manager),
            AllowedTargetsConfig(networks=[], port_range=None),
        )

        result = await service.unregister_routes_bulk([
            UnregisterRoutesItem(deployment_id=endpoint_id, route_ids=[uuid4()])
        ])

        assert len(result) == 1
        assert result[0].success is False
        assert "db down" in (result[0].error or "")
        circuit_manager.update_circuit_routes_bulk.assert_not_awaited()

    async def test_propagation_failure_surfaces_as_failed(self) -> None:
        """Worker propagation errors flip success → False so the next sync retries."""
        endpoint_id = DeploymentID(uuid4())
        circuit = _make_circuit(UUID(str(endpoint_id)))
        repo = AsyncMock(spec=EndpointRepository)
        repo.unregister_routes = AsyncMock(
            return_value=[
                UnregisteredRouteSet(
                    deployment_id=endpoint_id,
                    success=True,
                    error=None,
                    circuit=circuit,
                    old_routes=[],
                    unregistered_route_ids=[uuid4()],
                    already_absent_route_ids=[],
                )
            ]
        )
        circuit_manager = AsyncMock(spec=CircuitManager)
        circuit_manager.update_circuit_routes_bulk = AsyncMock(
            side_effect=RuntimeError("traefik unreachable")
        )
        service = EndpointService(
            cast(EndpointRepository, repo),
            cast(CircuitManager, circuit_manager),
            AllowedTargetsConfig(networks=[], port_range=None),
        )

        result = await service.unregister_routes_bulk([
            UnregisterRoutesItem(deployment_id=endpoint_id, route_ids=[uuid4()])
        ])

        assert len(result) == 1
        assert result[0].success is False
        assert "traefik unreachable" in (result[0].error or "")


@dataclass(frozen=True)
class _DeploymentRoute:
    deployment_id: DeploymentID
    route: RouteEntry


@dataclass(frozen=True)
class _RouteSyncCase:
    name: str
    sync_routes: Callable[
        [EndpointService, list[_DeploymentRoute]],
        Awaitable[Sequence[UpdatedRoutesItem | RegisteredRoutesItem]],
    ]
    repository_method: Callable[[AsyncMock], AsyncMock]


@dataclass(frozen=True)
class _RouteSyncOutcome:
    deployment_id: DeploymentID
    success: bool


@dataclass(frozen=True)
class _RoutesInsideAndOutsideAllowedNetworksSituation:
    endpoint_service: EndpointService
    repository: AsyncMock
    route_outside: _DeploymentRoute
    route_inside: _DeploymentRoute


@pytest.fixture
def routes_inside_and_outside_the_allowed_networks() -> (
    _RoutesInsideAndOutsideAllowedNetworksSituation
):
    route_outside = _DeploymentRoute(
        deployment_id=DeploymentID(uuid4()),
        route=RouteEntry(
            session_id=uuid4(), route_id=uuid4(), kernel_host="192.168.0.10", kernel_port=8000
        ),
    )
    route_inside = _DeploymentRoute(
        deployment_id=DeploymentID(uuid4()),
        route=RouteEntry(
            session_id=uuid4(), route_id=uuid4(), kernel_host="10.0.0.5", kernel_port=8000
        ),
    )
    repository = AsyncMock(spec=EndpointRepository)
    repository.update_routes = AsyncMock(
        return_value=[
            UpdatedRouteSet(
                deployment_id=route_inside.deployment_id,
                success=True,
                error=None,
                circuit=None,
                old_routes=[],
            )
        ]
    )
    repository.register_routes = AsyncMock(
        return_value=[
            RegisteredRouteSet(
                deployment_id=route_inside.deployment_id,
                success=True,
                error=None,
                circuit=None,
                old_routes=[],
                registered_route_ids=[route_inside.route.route_id],
                already_registered_route_ids=[],
            )
        ]
    )
    return _RoutesInsideAndOutsideAllowedNetworksSituation(
        endpoint_service=EndpointService(
            cast(EndpointRepository, repository),
            cast(CircuitManager, AsyncMock(spec=CircuitManager)),
            AllowedTargetsConfig(networks=[ip_network("10.0.0.0/24")], port_range=None),
        ),
        repository=repository,
        route_outside=route_outside,
        route_inside=route_inside,
    )


class TestRouteTargetsOutsideAllowedNetworks:
    @pytest.mark.parametrize(
        "case",
        [
            _RouteSyncCase(
                name="update",
                sync_routes=lambda service, deployment_routes: service.update_routes_bulk([
                    UpdateRoutesItem(deployment_id=entry.deployment_id, routes=[entry.route])
                    for entry in deployment_routes
                ]),
                repository_method=lambda repository: repository.update_routes,
            ),
            _RouteSyncCase(
                name="register",
                sync_routes=lambda service, deployment_routes: service.register_routes_bulk([
                    RegisterRoutesItem(deployment_id=entry.deployment_id, routes=[entry.route])
                    for entry in deployment_routes
                ]),
                repository_method=lambda repository: repository.register_routes,
            ),
        ],
        ids=lambda case: case.name,
    )
    async def test_only_the_endpoint_outside_fails(
        self,
        routes_inside_and_outside_the_allowed_networks: (
            _RoutesInsideAndOutsideAllowedNetworksSituation
        ),
        case: _RouteSyncCase,
    ) -> None:
        situation = routes_inside_and_outside_the_allowed_networks

        results = await case.sync_routes(
            situation.endpoint_service, [situation.route_outside, situation.route_inside]
        )

        assert [
            _RouteSyncOutcome(deployment_id=result.deployment_id, success=result.success)
            for result in results
        ] == [
            _RouteSyncOutcome(deployment_id=situation.route_outside.deployment_id, success=False),
            _RouteSyncOutcome(deployment_id=situation.route_inside.deployment_id, success=True),
        ]
        assert "not in the allowed networks" in (results[0].error or "")
        assert [
            item.deployment_id
            for item in case.repository_method(situation.repository).await_args_list[0].args[0]
        ] == [situation.route_inside.deployment_id]


# Avoid unused-import warning for pytest when the file is loaded but no
# fixture is referenced; keeps mypy/ruff/pants check quiet without
# adding suppression directives.
_ = pytest
