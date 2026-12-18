from __future__ import annotations

import asyncio
import gzip
from collections.abc import AsyncIterator
from dataclasses import dataclass, field
from datetime import UTC, datetime
from enum import StrEnum
from ipaddress import ip_network
from unittest.mock import ANY, AsyncMock, MagicMock
from uuid import UUID

import aiohttp
import pytest
import pytest_mock
from aiohttp import web
from aiohttp.test_utils import make_mocked_request

from ai.backend.appproxy.common.errors import ClientIPNotAllowed
from ai.backend.appproxy.common.types import (
    AppMode,
    FrontendMode,
    ProxyProtocol,
    RouteInfo,
)
from ai.backend.appproxy.worker.errors.ingress import (
    IngressFrontendNotRegisteredError,
    IngressNotRegisteredError,
)
from ai.backend.appproxy.worker.proxy.backend.pool import RoutePool
from ai.backend.appproxy.worker.proxy.frontend.http.port import PortFrontend
from ai.backend.appproxy.worker.types import Circuit, InferenceAppInfo, PortFrontendInfo
from ai.backend.common.dto.appproxy.v2.ingress.types import (
    Ingress,
    IngressAccess,
    IngressAccessMode,
    IngressAuthority,
)
from ai.backend.common.types import RuntimeVariant

_AUTHORITY = IngressAuthority("worker-1")
_PORT = 10200
_GZIP_REQUEST_BODY = gzip.compress(b'{"data": "' + b"a" * 1000 + b'"}')


def create_circuit(port: int) -> Circuit:
    return Circuit(
        id=UUID("d0e6f60c-f375-4454-b4d3-e8ee202fa372"),
        app="vllm",
        protocol=ProxyProtocol.HTTP,
        worker=UUID("00000000-0000-0000-0000-000000000000"),
        app_mode=AppMode.INTERACTIVE,
        frontend_mode=FrontendMode.PORT,
        frontend=PortFrontendInfo(port),
        port=port,
        app_info=InferenceAppInfo(
            endpoint_id=UUID("b9567a3b-3ca1-4d8f-b8eb-a9567073808d"),
            runtime_variant=RuntimeVariant("vllm"),
        ),
        subdomain=None,
        runtime_variant=RuntimeVariant("vllm"),
        envs={},
        arguments=None,
        open_to_public=False,
        allowed_client_ips=None,
        user_id=UUID("f38dea23-50fa-42a0-b5ae-338f5f4693f4"),
        access_key="AKIAIOSFODNN7EXAMPLE",
        endpoint_id=None,
        route_info=[
            RouteInfo(
                route_id=UUID("4eeb260b-6cc5-4362-baf3-ea978388becd"),
                session_id=UUID("f5cd34ba-ae53-4537-a813-09f38496443d"),
                session_name=None,
                kernel_host="127.0.0.1",
                kernel_port=30729,
                protocol=ProxyProtocol.HTTP,
                traffic_ratio=1.0,
            )
        ],
        session_ids=[UUID("f5cd34ba-ae53-4537-a813-09f38496443d")],
        created_at=datetime(2024, 7, 16, 5, 45, 45, 982446, tzinfo=UTC),
        updated_at=datetime(2024, 7, 16, 5, 45, 45, 982452, tzinfo=UTC),
    )


class _IngressPresence(StrEnum):
    HELD = "held"
    REMOVED = "removed"
    NEVER_HELD = "never-held"


@dataclass(frozen=True)
class _PortSlotCase:
    name: str
    backend_registered: bool = True
    ingress_presence: _IngressPresence = _IngressPresence.HELD
    allowed_client_ips: list[str] = field(default_factory=list)
    client_ip: str = "10.0.0.1"


@dataclass(frozen=True)
class _PortSlotSituation:
    frontend: PortFrontend
    request: web.Request
    handler: AsyncMock
    circuit: Circuit
    held_ingress: Ingress
    backend: MagicMock
    read_ingress: AsyncMock
    ensure_credential: AsyncMock


@dataclass(frozen=True)
class _ServingPortFrontend:
    port: int
    bodies_received_by_backend: list[bytes]
    hanging_handler_started: asyncio.Event
    hanging_handler_cancelled: asyncio.Event


@dataclass(frozen=True)
class _FrontendServingAnIngress:
    frontend: PortFrontend
    served_ingress: Ingress
    ingress_with_a_new_route: Ingress
    update_route_pool: MagicMock
    close_route_pool: MagicMock


@pytest.fixture
async def serving_port_frontend(
    mocker: pytest_mock.MockerFixture,
    unused_tcp_port: int,
) -> AsyncIterator[_ServingPortFrontend]:
    root_context = mocker.MagicMock()
    proxy_worker_config = root_context.local_config.proxy_worker
    proxy_worker_config.tls_listen = False
    proxy_worker_config.trusted_proxies = []
    proxy_worker_config.max_header_field_size = 8190
    proxy_worker_config.port_proxy.bind_host = "127.0.0.1"
    proxy_worker_config.port_proxy.bind_port_range = (unused_tcp_port, unused_tcp_port)
    bodies_received_by_backend: list[bytes] = []
    hanging_handler_started = asyncio.Event()
    hanging_handler_cancelled = asyncio.Event()

    async def record_request_body(request: web.Request) -> web.Response:
        if request.path == "/hang":
            hanging_handler_started.set()
            try:
                await asyncio.Event().wait()
            except asyncio.CancelledError:
                hanging_handler_cancelled.set()
                raise
        bodies_received_by_backend.append(await request.read())
        return web.Response()

    frontend = PortFrontend(root_context=root_context)
    circuit = create_circuit(unused_tcp_port).model_copy(update={"open_to_public": True})
    frontend.backends = {
        circuit.to_ingress_frontend().key(): mocker.MagicMock(
            proxy_http=record_request_body, circuit=circuit
        )
    }
    root_context.ingress_state.reader.get = mocker.AsyncMock(
        return_value=circuit.to_ingress(_AUTHORITY)
    )
    await frontend.start()
    yield _ServingPortFrontend(
        port=unused_tcp_port,
        bodies_received_by_backend=bodies_received_by_backend,
        hanging_handler_started=hanging_handler_started,
        hanging_handler_cancelled=hanging_handler_cancelled,
    )
    await frontend.stop()


class TestPortFrontend:
    @pytest.fixture
    def port_slot_situation(
        self, mocker: pytest_mock.MockerFixture, case: _PortSlotCase
    ) -> _PortSlotSituation:
        circuit = create_circuit(_PORT)
        held_ingress = circuit.to_ingress(_AUTHORITY).model_copy(
            update={
                "access": IngressAccess(
                    mode=IngressAccessMode.PUBLIC,
                    allowed_client_ips=[ip_network(cidr) for cidr in case.allowed_client_ips],
                )
            }
        )
        root_context = mocker.MagicMock()
        match case.ingress_presence:
            case _IngressPresence.HELD:
                root_context.ingress_state.reader.get = mocker.AsyncMock(return_value=held_ingress)
            case _IngressPresence.REMOVED:
                root_context.ingress_state.reader.get = mocker.AsyncMock(return_value=None)
            case _IngressPresence.NEVER_HELD:
                root_context.ingress_state.reader.get = mocker.AsyncMock(
                    side_effect=IngressNotRegisteredError("no layer holds the frontend")
                )
        frontend = PortFrontend(root_context=root_context)
        backend = mocker.MagicMock(circuit=circuit)
        if case.backend_registered:
            frontend.backends[circuit.to_ingress_frontend().key()] = backend
        app = web.Application()
        app["port"] = _PORT
        return _PortSlotSituation(
            frontend=frontend,
            request=make_mocked_request(method="GET", path="/", headers={}, app=app).clone(
                remote=case.client_ip
            ),
            handler=mocker.AsyncMock(return_value=web.Response(text="success")),
            circuit=circuit,
            held_ingress=held_ingress,
            backend=backend,
            read_ingress=root_context.ingress_state.reader.get,
            ensure_credential=mocker.patch.object(frontend, "ensure_credential"),
        )

    @pytest.mark.parametrize(
        "case",
        [
            _PortSlotCase(name="no-backend", backend_registered=False),
            _PortSlotCase(name="ingress-never-held", ingress_presence=_IngressPresence.NEVER_HELD),
            _PortSlotCase(name="ingress-removed", ingress_presence=_IngressPresence.REMOVED),
        ],
        ids=lambda case: case.name,
    )
    async def test_unregistered_slot_is_rejected(
        self, case: _PortSlotCase, port_slot_situation: _PortSlotSituation
    ) -> None:
        situation = port_slot_situation
        with pytest.raises(IngressFrontendNotRegisteredError):
            await situation.frontend.ensure_ingress_middleware(situation.request, situation.handler)
        situation.handler.assert_not_awaited()

    @pytest.mark.parametrize(
        "case",
        [
            _PortSlotCase(name="open-allowlist"),
            _PortSlotCase(
                name="client-inside-the-allowlist",
                allowed_client_ips=["10.0.0.0/8"],
                client_ip="10.0.0.1",
            ),
        ],
        ids=lambda case: case.name,
    )
    async def test_registered_slot_reaches_the_handler_with_its_backend(
        self, case: _PortSlotCase, port_slot_situation: _PortSlotSituation
    ) -> None:
        situation = port_slot_situation
        response = await situation.frontend.ensure_ingress_middleware(
            situation.request, situation.handler
        )
        assert isinstance(response, web.Response)
        assert response.text == "success"
        assert situation.request["backend"] is situation.backend
        situation.read_ingress.assert_awaited_once_with(
            situation.circuit.to_ingress_frontend().key()
        )
        situation.ensure_credential.assert_awaited_once_with(
            situation.request, situation.held_ingress, situation.backend
        )

    @pytest.mark.parametrize(
        "case",
        [
            _PortSlotCase(
                name="client-outside-the-allowlist",
                allowed_client_ips=["192.168.0.0/24"],
                client_ip="10.0.0.1",
            ),
            _PortSlotCase(
                name="unparsable-remote",
                allowed_client_ips=["192.168.0.0/24"],
                client_ip="not-an-ip",
            ),
        ],
        ids=lambda case: case.name,
    )
    async def test_client_outside_the_ingress_allowlist_is_rejected(
        self, case: _PortSlotCase, port_slot_situation: _PortSlotSituation
    ) -> None:
        situation = port_slot_situation
        with pytest.raises(ClientIPNotAllowed):
            await situation.frontend.ensure_ingress_middleware(situation.request, situation.handler)
        situation.handler.assert_not_awaited()

    async def test_proxy_passes_compressed_request_body_as_received(
        self,
        serving_port_frontend: _ServingPortFrontend,
    ) -> None:
        async with aiohttp.ClientSession() as session:
            async with session.post(
                f"http://127.0.0.1:{serving_port_frontend.port}/",
                data=_GZIP_REQUEST_BODY,
                headers={"Content-Encoding": "gzip"},
            ) as response:
                assert response.status == 200

        assert serving_port_frontend.bodies_received_by_backend == [_GZIP_REQUEST_BODY]

    async def test_client_disconnect_cancels_the_backend_handler(
        self,
        serving_port_frontend: _ServingPortFrontend,
    ) -> None:
        async with aiohttp.ClientSession() as session:
            request = asyncio.create_task(
                session.post(f"http://127.0.0.1:{serving_port_frontend.port}/hang", data=b"{}")
            )
            await asyncio.wait_for(serving_port_frontend.hanging_handler_started.wait(), 5)
            request.cancel()
            await asyncio.gather(request, return_exceptions=True)

        await asyncio.wait_for(serving_port_frontend.hanging_handler_cancelled.wait(), 5)


class TestIngressLifecycle:
    @pytest.fixture
    async def frontend_serving_an_ingress(
        self, mocker: pytest_mock.MockerFixture
    ) -> AsyncIterator[_FrontendServingAnIngress]:
        root_context = mocker.MagicMock()
        proxy_worker_config = root_context.local_config.proxy_worker
        proxy_worker_config.client_pool_cleanup_interval = 60.0
        proxy_worker_config.client_pool_keep_inflight_sessions = False
        circuit = create_circuit(_PORT)
        served_ingress = circuit.to_ingress(_AUTHORITY)
        circuit_with_a_new_route = circuit.model_copy(
            update={
                "route_info": [
                    RouteInfo(
                        route_id=UUID("5a1f0b7e-2d0c-4f43-9a3e-0d6c7b1e8f21"),
                        session_id=UUID("c2a4e6f8-1b3d-4c5e-8f7a-9b0c1d2e3f40"),
                        session_name=None,
                        kernel_host="127.0.0.2",
                        kernel_port=30730,
                        protocol=ProxyProtocol.HTTP,
                        traffic_ratio=1.0,
                    )
                ]
            }
        )
        frontend = PortFrontend(root_context=root_context)
        frontend.backends[served_ingress.frontend.key()] = await frontend.initialize_backend(
            served_ingress, circuit
        )
        yield _FrontendServingAnIngress(
            frontend=frontend,
            served_ingress=served_ingress,
            ingress_with_a_new_route=circuit_with_a_new_route.to_ingress(_AUTHORITY),
            update_route_pool=mocker.spy(RoutePool, "update"),
            close_route_pool=mocker.spy(RoutePool, "close"),
        )
        await frontend.remove_all_ingresses()

    async def test_update_hands_the_new_ingress_to_the_backend_and_its_route_pool(
        self, frontend_serving_an_ingress: _FrontendServingAnIngress
    ) -> None:
        situation = frontend_serving_an_ingress
        await situation.frontend.update_ingress(situation.ingress_with_a_new_route)

        backend = situation.frontend.backends[situation.served_ingress.frontend.key()]
        assert backend.ingress == situation.ingress_with_a_new_route
        situation.update_route_pool.assert_called_once_with(
            ANY, situation.ingress_with_a_new_route.backend
        )

    async def test_remove_closes_the_route_pool_and_drops_the_backend(
        self, frontend_serving_an_ingress: _FrontendServingAnIngress
    ) -> None:
        situation = frontend_serving_an_ingress
        await situation.frontend.remove_ingress(situation.served_ingress.frontend)

        assert situation.frontend.backends == {}
        situation.close_route_pool.assert_called_once()
