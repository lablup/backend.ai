import asyncio
import socket
from collections.abc import AsyncGenerator, AsyncIterator, Mapping, Sequence
from contextlib import asynccontextmanager
from dataclasses import dataclass, field
from functools import partial
from typing import Any, Final, Self, cast
from unittest.mock import AsyncMock, MagicMock

import aiohttp
import pytest
import yarl
from aiohttp import web
from aiohttp.test_utils import make_mocked_request
from aiohttp.typedefs import Handler, Middleware
from multidict import CIMultiDict, CIMultiDictProxy

from ai.backend.common.clients.http_client.client_pool import ClientPool, tcp_client_session_factory
from ai.backend.common.endpoint_pool.exceptions import NoHealthyEndpointError
from ai.backend.common.endpoint_pool.pool import HealthyEndpointPool
from ai.backend.common.endpoint_pool.strategy import RoundRobinStrategy
from ai.backend.common.endpoint_pool.types import EndpointPoolSpec
from ai.backend.common.web.session import SESSION_KEY, STORAGE_KEY, Session
from ai.backend.web.errors import ManagerConnectionUnavailable
from ai.backend.web.proxy import (
    _UPSTREAM_BUFFER_MAX_MESSAGES,
    WebSocketProxy,
    _direct_acquire,
    _run_proxy_request,
    web_handler,
    web_plugin_handler,
    websocket_handler,
)
from ai.backend.web.server import client_ctx


@pytest.fixture
async def empty_pool() -> AsyncIterator[HealthyEndpointPool]:
    pool = HealthyEndpointPool(
        endpoints=[],
        spec=EndpointPoolSpec("/readyz", 3600, 3, 60, 1),
        strategy=RoundRobinStrategy(),
        probe_session_factory=MagicMock(),
    )
    try:
        yield pool
    finally:
        await pool.close()


async def test_proxy_converts_pool_unavailable_to_web_503(empty_pool: HealthyEndpointPool) -> None:
    request = MagicMock(spec=web.Request)
    with pytest.raises(ManagerConnectionUnavailable) as exc_info:
        await _run_proxy_request(
            request,
            endpoint_pool=empty_pool,
            path="/test",
            is_anonymous=True,
            http_headers_to_forward_extra=None,
            log_prefix="test",
        )
    error = exc_info.value
    assert error.status == 503
    assert isinstance(error.__cause__, NoHealthyEndpointError)
    assert error.extra_msg == error.__cause__.extra_msg


async def test_sticky_websocket_converts_pool_unavailable_to_web_503(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    session = Session(None, data=None, new=True)
    session["api_endpoints"] = {"app1": "http://m1"}
    request = MagicMock(spec=web.Request)
    request.get = lambda key, default=None: {SESSION_KEY: session}.get(key, default)
    request.query = {"app": "app1"}
    async with _endpoint_pool(["http://m1"]) as endpoint_pool:
        # The saved endpoint passes the health check but is gone by the time it is acquired.
        monkeypatch.setattr(
            endpoint_pool,
            "acquire_sticky",
            MagicMock(side_effect=NoHealthyEndpointError("endpoint 'http://m1' is not healthy")),
        )
        with pytest.raises(ManagerConnectionUnavailable) as exc_info:
            await websocket_handler(request, endpoint_pool=endpoint_pool, is_anonymous=True)
    error = exc_info.value
    assert error.status == 503
    assert isinstance(error.__cause__, NoHealthyEndpointError)
    assert error.extra_msg == error.__cause__.extra_msg


@pytest.fixture
async def client_pool() -> AsyncIterator[ClientPool]:
    pool = ClientPool(
        partial(tcp_client_session_factory, ssl=False, limit=10, limit_per_host=5),
        cleanup_interval_seconds=100,
    )
    try:
        yield pool
    finally:
        await pool.close()


async def test_proxy_forwards_act_as_header_upstream(
    aiohttp_server: Any, aiohttp_client: Any, client_pool: ClientPool
) -> None:
    received: list[CIMultiDictProxy[str]] = []

    async def upstream_handler(request: web.Request) -> web.Response:
        received.append(request.headers)
        return web.json_response({})

    upstream_app = web.Application()
    upstream_app.router.add_route("*", "/{path:.*}", upstream_handler)
    upstream = await aiohttp_server(upstream_app)

    async def frontend_handler(request: web.Request) -> web.StreamResponse:
        return await _run_proxy_request(
            request,
            endpoint_pool=None,
            static_endpoint=str(upstream.make_url("/")),
            path=request.match_info["path"],
            is_anonymous=True,
            http_headers_to_forward_extra=None,
            log_prefix="test",
        )

    frontend_app = web.Application()
    frontend_app["config"] = MagicMock(api=MagicMock(domain="default", ssl_verify=False))
    frontend_app["client_pool"] = client_pool
    frontend_app.router.add_route("*", "/func/{path:.*}", frontend_handler)
    client = await aiohttp_client(frontend_app)

    act_as = "f38dea23-50fa-42a0-b5ae-338f5f4693f4"
    resp = await client.get("/func/admin/gql", headers=CIMultiDict({"X-BackendAI-Act-As": act_as}))

    assert resp.status == 200
    assert received[0]["X-BackendAI-Act-As"] == act_as


@pytest.fixture
async def signup_upstream(aiohttp_server: Any) -> AsyncIterator[tuple[str, list[str]]]:
    received: list[str] = []

    async def upstream_handler(request: web.Request) -> web.Response:
        received.append(request.path)
        return web.json_response({})

    upstream_app = web.Application()
    upstream_app.router.add_route("*", "/{path:.*}", upstream_handler)
    upstream = await aiohttp_server(upstream_app)
    yield str(upstream.make_url("/")), received


async def _signup_gated_client(
    aiohttp_client: Any, client_pool: ClientPool, upstream_url: str, *, enable_signup: bool
) -> Any:
    endpoint_pool = MagicMock()
    endpoint_pool.acquire = lambda *, exclude=(): _direct_acquire(upstream_url)
    app = web.Application()
    app["config"] = MagicMock(
        api=MagicMock(domain="default", ssl_verify=False),
        service=MagicMock(enable_signup=enable_signup),
    )
    app["client_pool"] = client_pool
    app.router.add_route(
        "POST",
        "/func/{path:auth/signup}",
        partial(web_plugin_handler, endpoint_pool=endpoint_pool, is_anonymous=True),
    )
    app.router.add_route(
        "*",
        "/func/{path:.*$}",
        partial(web_handler, endpoint_pool=endpoint_pool, is_anonymous=True),
    )
    return await aiohttp_client(app)


@pytest.mark.parametrize(
    ("method", "path"),
    [
        ("POST", "/func/auth/signup"),
        ("POST", "/func/auth/signup/"),
        ("PUT", "/func/auth/signup"),
    ],
)
async def test_signup_is_rejected_when_disabled(
    aiohttp_client: Any,
    client_pool: ClientPool,
    signup_upstream: tuple[str, list[str]],
    method: str,
    path: str,
) -> None:
    upstream_url, received = signup_upstream
    client = await _signup_gated_client(
        aiohttp_client, client_pool, upstream_url, enable_signup=False
    )

    resp = await client.request(method, path, json={"email": "user@example.com"})

    assert resp.status == 403
    assert received == []


async def test_signup_is_forwarded_when_enabled(
    aiohttp_client: Any, client_pool: ClientPool, signup_upstream: tuple[str, list[str]]
) -> None:
    upstream_url, received = signup_upstream
    client = await _signup_gated_client(
        aiohttp_client, client_pool, upstream_url, enable_signup=True
    )

    resp = await client.post("/func/auth/signup", json={"email": "user@example.com"})

    assert resp.status == 200
    assert received == ["/auth/signup"]


@dataclass
class _Upstream:
    url: str
    received: list[bytes] = field(default_factory=list)


@pytest.fixture
def refused_endpoint() -> str:
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        port = sock.getsockname()[1]
    return f"http://127.0.0.1:{port}/"


@pytest.fixture
async def ok_upstream(aiohttp_server: Any) -> _Upstream:
    upstream = _Upstream(url="")

    async def handler(request: web.Request) -> web.Response:
        upstream.received.append(await request.read())
        return web.json_response({})

    app = web.Application()
    app.router.add_route("*", "/{path:.*}", handler)
    server = await aiohttp_server(app)
    upstream.url = str(server.make_url("/"))
    return upstream


@pytest.fixture
async def failing_upstreams(aiohttp_server: Any) -> tuple[list[str], list[bytes]]:
    """Two upstreams that answer 500 and share one record of received requests."""
    received: list[bytes] = []

    async def handler(request: web.Request) -> web.Response:
        received.append(await request.read())
        return web.json_response({"title": "failed"}, status=500)

    urls: list[str] = []
    for _ in range(2):
        app = web.Application()
        app.router.add_route("*", "/{path:.*}", handler)
        server = await aiohttp_server(app)
        urls.append(str(server.make_url("/")))
    return urls, received


@pytest.fixture
async def disconnecting_upstreams() -> AsyncIterator[tuple[list[str], list[bytes]]]:
    """Two upstreams that read the request head and close without a response."""
    received: list[bytes] = []

    async def handle(reader: asyncio.StreamReader, writer: asyncio.StreamWriter) -> None:
        received.append(await reader.readuntil(b"\r\n\r\n"))
        writer.close()

    servers = [await asyncio.start_server(handle, "127.0.0.1", 0) for _ in range(2)]
    try:
        yield [f"http://127.0.0.1:{s.sockets[0].getsockname()[1]}/" for s in servers], received
    finally:
        for server in servers:
            server.close()
            await server.wait_closed()


@asynccontextmanager
async def _endpoint_pool(endpoints: list[str]) -> AsyncGenerator[HealthyEndpointPool]:
    pool = HealthyEndpointPool(
        endpoints=endpoints,
        spec=EndpointPoolSpec("/readyz", 3600, 3, 60, 1),
        strategy=RoundRobinStrategy(),
        probe_session_factory=lambda _endpoint: MagicMock(close=AsyncMock()),
    )
    try:
        yield pool
    finally:
        await pool.close()


async def _proxy_client(
    aiohttp_client: Any,
    client_pool: ClientPool,
    endpoint_pool: HealthyEndpointPool,
    middlewares: Sequence[Middleware] = (),
) -> Any:
    app = web.Application(middlewares=middlewares)
    app["config"] = MagicMock(
        api=MagicMock(domain="default", ssl_verify=False),
        service=MagicMock(enable_signup=True),
    )
    app["client_pool"] = client_pool
    app.router.add_route(
        "*",
        "/func/{path:.*$}",
        partial(web_handler, endpoint_pool=endpoint_pool, is_anonymous=True),
    )
    return await aiohttp_client(app)


class TestResendToAnotherEndpoint:
    async def test_refused_request_is_resent_with_its_body(
        self,
        aiohttp_client: Any,
        client_pool: ClientPool,
        refused_endpoint: str,
        ok_upstream: _Upstream,
    ) -> None:
        body = b"x" * (256 * 1024)
        async with _endpoint_pool([refused_endpoint, ok_upstream.url]) as endpoint_pool:
            client = await _proxy_client(aiohttp_client, client_pool, endpoint_pool)

            resp = await client.post("/func/folders", data=body)

            assert resp.status == 200
            assert ok_upstream.received == [body]
            assert not endpoint_pool.is_healthy(refused_endpoint)

    async def test_refused_request_without_another_endpoint_is_unreachable(
        self, aiohttp_client: Any, client_pool: ClientPool, refused_endpoint: str
    ) -> None:
        async with _endpoint_pool([refused_endpoint]) as endpoint_pool:
            client = await _proxy_client(aiohttp_client, client_pool, endpoint_pool)

            resp = await client.get("/func/folders")

            assert resp.status == 502

    async def test_error_response_is_passed_through_without_resend(
        self,
        aiohttp_client: Any,
        client_pool: ClientPool,
        failing_upstreams: tuple[list[str], list[bytes]],
    ) -> None:
        urls, received = failing_upstreams
        async with _endpoint_pool(urls) as endpoint_pool:
            client = await _proxy_client(aiohttp_client, client_pool, endpoint_pool)

            resp = await client.post("/func/folders", data=b"payload")

            assert resp.status == 500
            assert received == [b"payload"]

    async def test_disconnect_after_connect_is_not_resent(
        self,
        aiohttp_client: Any,
        client_pool: ClientPool,
        disconnecting_upstreams: tuple[list[str], list[bytes]],
    ) -> None:
        urls, received = disconnecting_upstreams
        async with _endpoint_pool(urls) as endpoint_pool:
            client = await _proxy_client(aiohttp_client, client_pool, endpoint_pool)

            resp = await client.post("/func/folders", data=b"payload")

            assert resp.status == 502
            assert len(received) == 1


@pytest.fixture
async def streaming_upstream(aiohttp_server: Any) -> _Upstream:
    """An upstream that keeps streaming the response body until its peer closes."""

    async def handler(request: web.Request) -> web.StreamResponse:
        resp = web.StreamResponse()
        await resp.prepare(request)
        while True:
            await resp.write(b"x" * 1024)
            await asyncio.sleep(0.01)

    app = web.Application()
    app.router.add_route("*", "/{path:.*}", handler)
    server = await aiohttp_server(app)
    return _Upstream(url=str(server.make_url("/")))


@pytest.fixture
async def request_whose_client_left_mid_body(client_pool: ClientPool) -> web.Request:
    app = web.Application()
    app["config"] = MagicMock(api=MagicMock(domain="default", ssl_verify=False))
    app["client_pool"] = client_pool
    body = aiohttp.StreamReader(MagicMock(), 2**16, loop=asyncio.get_running_loop())
    body.feed_data(b'{"query": "{')
    request = make_mocked_request(
        "POST",
        "/func/admin/gql",
        headers={"Content-Type": "application/json", "Content-Length": "100"},
        app=app,
        payload=body,
    )
    # What aiohttp does to the request when its client connection is lost.
    request.protocol.transport = None
    body.set_exception(ConnectionResetError("Connection lost"))
    return request


class TestClientDisconnect:
    async def test_client_disconnect_is_not_counted_against_upstream(
        self,
        aiohttp_client: Any,
        client_pool: ClientPool,
        streaming_upstream: _Upstream,
    ) -> None:
        finished: asyncio.Queue[None] = asyncio.Queue()

        @web.middleware
        async def notify_finished(request: web.Request, handler: Handler) -> web.StreamResponse:
            try:
                return await handler(request)
            finally:
                finished.put_nowait(None)

        async with _endpoint_pool([streaming_upstream.url]) as endpoint_pool:
            client = await _proxy_client(
                aiohttp_client, client_pool, endpoint_pool, middlewares=[notify_finished]
            )

            # The failure threshold is 3, so 3 disconnects would mark the endpoint unhealthy.
            for _ in range(3):
                resp = await client.get("/func/folders")
                await resp.content.readany()
                resp.close()
                await asyncio.wait_for(finished.get(), timeout=5)

            assert endpoint_pool.is_healthy(streaming_upstream.url)

    async def test_client_disconnect_while_request_body_is_forwarded_answers_499(
        self,
        request_whose_client_left_mid_body: web.Request,
        ok_upstream: _Upstream,
    ) -> None:
        async with _endpoint_pool([ok_upstream.url]) as endpoint_pool:
            resp = await _run_proxy_request(
                request_whose_client_left_mid_body,
                endpoint_pool=endpoint_pool,
                path="/admin/gql",
                is_anonymous=True,
                http_headers_to_forward_extra=None,
                log_prefix="test",
            )

        assert resp.status == 499


@dataclass
class _SessionStore:
    session: Session
    saved: asyncio.Event
    updates: list[Mapping[str, Any]] = field(default_factory=list)


@pytest.fixture
async def ws_upstream(aiohttp_server: Any) -> _Upstream:
    """Echoes each websocket text message back once."""
    upstream = _Upstream(url="")

    async def handler(request: web.Request) -> web.WebSocketResponse:
        ws = web.WebSocketResponse()
        await ws.prepare(request)
        async for msg in ws:
            if msg.type == aiohttp.WSMsgType.TEXT:
                upstream.received.append(msg.data.encode())
                await ws.send_str(msg.data)
        return ws

    app = web.Application()
    app.router.add_route("GET", "/{path:.*}", handler)
    server = await aiohttp_server(app)
    upstream.url = str(server.make_url("/"))
    return upstream


async def _ws_proxy_client(
    aiohttp_client: Any,
    client_pool: ClientPool,
    endpoint_pool: HealthyEndpointPool,
    store: _SessionStore,
) -> Any:
    async def update_session(
        _request: web.Request,
        _response: web.StreamResponse,
        values: Mapping[str, Any],
        *_args: Any,
    ) -> None:
        store.updates.append(values)
        store.saved.set()

    storage = MagicMock()
    storage.update_session = AsyncMock(side_effect=update_session)

    @web.middleware
    async def session_middleware(request: web.Request, handler: Handler) -> web.StreamResponse:
        request[SESSION_KEY] = store.session
        request[STORAGE_KEY] = storage
        return await handler(request)

    app = web.Application(middlewares=[session_middleware])
    app["config"] = MagicMock(
        api=MagicMock(domain="default", ssl_verify=False),
        service=MagicMock(enable_signup=True),
        session=MagicMock(login_session_extension_sec=None),
    )
    app["client_pool"] = client_pool
    app.router.add_route(
        "*",
        "/func/{path:.*$}",
        partial(web_handler, endpoint_pool=endpoint_pool, is_anonymous=True),
    )
    return await aiohttp_client(app)


def _stored_session() -> Session:
    return Session(
        "session-key",
        data={"session": {"authenticated": True, "token": {"type": "keypair"}}},
        new=False,
    )


class TestStickyWebsocket:
    async def test_refused_saved_endpoint_reconnects_to_another_and_saves_it(
        self,
        aiohttp_client: Any,
        client_pool: ClientPool,
        refused_endpoint: str,
        ws_upstream: _Upstream,
    ) -> None:
        session = _stored_session()
        session["api_endpoints"] = {"app1": refused_endpoint}
        store = _SessionStore(session=session, saved=asyncio.Event())
        async with _endpoint_pool([refused_endpoint, ws_upstream.url]) as endpoint_pool:
            client = await _ws_proxy_client(aiohttp_client, client_pool, endpoint_pool, store)

            async with client.ws_connect("/func/stream?app=app1") as ws:
                await ws.send_str("ping")
                reply = await ws.receive_str()
            async with asyncio.timeout(5):
                await store.saved.wait()

            assert reply == "ping"
            assert ws_upstream.received == [b"ping"]
            assert store.updates == [{"api_endpoints": {"app1": ws_upstream.url}}]
            assert not endpoint_pool.is_healthy(refused_endpoint)

    async def test_healthy_saved_endpoint_is_kept(
        self,
        aiohttp_client: Any,
        client_pool: ClientPool,
        refused_endpoint: str,
        ws_upstream: _Upstream,
    ) -> None:
        session = _stored_session()
        session["api_endpoints"] = {"app1": ws_upstream.url}
        store = _SessionStore(session=session, saved=asyncio.Event())
        async with _endpoint_pool([refused_endpoint, ws_upstream.url]) as endpoint_pool:
            client = await _ws_proxy_client(aiohttp_client, client_pool, endpoint_pool, store)

            async with client.ws_connect("/func/stream?app=app1") as ws:
                await ws.send_str("ping")
                reply = await ws.receive_str()

            assert reply == "ping"
            assert ws_upstream.received == [b"ping"]
            assert not store.saved.is_set()
            assert endpoint_pool.is_healthy(refused_endpoint)

    async def test_the_endpoint_is_added_to_the_ones_recorded_for_other_apps(
        self,
        aiohttp_client: Any,
        client_pool: ClientPool,
        ws_upstream: _Upstream,
    ) -> None:
        session = _stored_session()
        session["api_endpoints"] = {"app0": "http://other-manager"}
        store = _SessionStore(session=session, saved=asyncio.Event())
        async with _endpoint_pool([ws_upstream.url]) as endpoint_pool:
            client = await _ws_proxy_client(aiohttp_client, client_pool, endpoint_pool, store)

            async with client.ws_connect("/func/stream?app=app1") as ws:
                await ws.send_str("ping")
                await ws.receive_str()
            async with asyncio.timeout(5):
                await store.saved.wait()

            assert store.updates == [
                {"api_endpoints": {"app0": "http://other-manager", "app1": ws_upstream.url}}
            ]


class _ClientWebSocketStub:
    """The client side of the proxy: sends ``messages`` until closed, then stays connected."""

    closed: bool
    read_count: int
    _messages: Sequence[aiohttp.WSMessage]
    _closed_event: asyncio.Event

    def __init__(self, messages: Sequence[aiohttp.WSMessage]) -> None:
        self.closed = False
        self.read_count = 0
        self._messages = messages
        self._closed_event = asyncio.Event()

    async def __aiter__(self) -> AsyncIterator[aiohttp.WSMessage]:
        for message in self._messages:
            if self.closed:
                return
            self.read_count += 1
            yield message
        await self._closed_event.wait()

    async def close(self) -> None:
        self.closed = True
        self._closed_event.set()


class _UpstreamWebSocketStub:
    """The upstream side of the proxy, which does not read: it sends nothing, and a write to it
    never finishes, even after it closes, as aiohttp waits on a transport that does not drain."""

    closed: bool
    write_started: asyncio.Event
    _closed_event: asyncio.Event

    def __init__(self, *, closed: bool) -> None:
        self.closed = closed
        self.write_started = asyncio.Event()
        self._closed_event = asyncio.Event()
        if closed:
            self._closed_event.set()

    def __aiter__(self) -> Self:
        return self

    async def __anext__(self) -> aiohttp.WSMessage:
        await self._closed_event.wait()
        raise StopAsyncIteration

    async def send_bytes(self, data: bytes) -> None:
        self.write_started.set()
        await asyncio.get_running_loop().create_future()

    async def close(self) -> None:
        self.closed = True
        self._closed_event.set()


@dataclass
class _RunningWebSocketProxy:
    client: _ClientWebSocketStub
    upstream: _UpstreamWebSocketStub
    proxying: asyncio.Task[None]


@asynccontextmanager
async def _running_websocket_proxy(
    client: _ClientWebSocketStub, upstream: _UpstreamWebSocketStub
) -> AsyncGenerator[_RunningWebSocketProxy]:
    proxy = WebSocketProxy(
        cast(aiohttp.ClientWebSocketResponse, upstream), cast(web.WebSocketResponse, client)
    )
    proxying = asyncio.create_task(proxy.proxy())
    try:
        yield _RunningWebSocketProxy(client=client, upstream=upstream, proxying=proxying)
    finally:
        proxying.cancel()
        await upstream.close()
        await asyncio.gather(proxying, return_exceptions=True)
        if proxy.downstream_task is not None:
            await proxy.downstream_task


_BINARY_MESSAGE: Final = aiohttp.WSMessage(type=aiohttp.WSMsgType.BINARY, data=b"data", extra=None)


@pytest.fixture
async def proxy_with_upstream_not_reading() -> AsyncIterator[_RunningWebSocketProxy]:
    client = _ClientWebSocketStub([_BINARY_MESSAGE] * (_UPSTREAM_BUFFER_MAX_MESSAGES * 4))
    async with _running_websocket_proxy(client, _UpstreamWebSocketStub(closed=False)) as running:
        yield running


@pytest.fixture
async def proxy_with_closed_upstream() -> AsyncIterator[_RunningWebSocketProxy]:
    client = _ClientWebSocketStub([])
    async with _running_websocket_proxy(client, _UpstreamWebSocketStub(closed=True)) as running:
        yield running


class TestWebSocketProxy:
    async def test_client_is_read_up_to_the_buffer_while_the_upstream_is_not_reading(
        self, proxy_with_upstream_not_reading: _RunningWebSocketProxy
    ) -> None:
        await proxy_with_upstream_not_reading.upstream.write_started.wait()

        # Besides the buffer: one message in the pending write, one waiting for room.
        assert (
            proxy_with_upstream_not_reading.client.read_count <= _UPSTREAM_BUFFER_MAX_MESSAGES + 2
        )

    async def test_client_is_closed_when_the_upstream_has_closed(
        self, proxy_with_closed_upstream: _RunningWebSocketProxy
    ) -> None:
        async with asyncio.timeout(5):
            await asyncio.shield(proxy_with_closed_upstream.proxying)

        assert proxy_with_closed_upstream.client.closed

    async def test_client_is_closed_when_the_upstream_closes_with_the_buffer_full(
        self, proxy_with_upstream_not_reading: _RunningWebSocketProxy
    ) -> None:
        await proxy_with_upstream_not_reading.upstream.write_started.wait()
        await proxy_with_upstream_not_reading.upstream.close()

        async with asyncio.timeout(5):
            await asyncio.shield(proxy_with_upstream_not_reading.proxying)

        assert proxy_with_upstream_not_reading.client.closed


@pytest.fixture
async def server_client_pool() -> AsyncIterator[ClientPool]:
    config = MagicMock(api=MagicMock(ssl_verify=False, connection_limit=10))
    async with client_ctx(config, web.Application()) as pool:
        try:
            yield pool
        finally:
            await pool.close()


@pytest.fixture
async def cookie_upstream(aiohttp_server: Any) -> tuple[str, list[str | None]]:
    """Records each request's Cookie header and sets a cookie on every response."""
    received: list[str | None] = []

    async def handler(request: web.Request) -> web.Response:
        received.append(request.headers.get("Cookie"))
        resp = web.json_response({})
        resp.set_cookie("upstream", "set-by-manager")
        return resp

    app = web.Application()
    app.router.add_route("*", "/{path:.*}", handler)
    server = await aiohttp_server(app)
    return str(server.make_url("/")), received


async def _cookie_proxy_client(
    aiohttp_client: Any,
    client_pool: ClientPool,
    endpoint_pool: HealthyEndpointPool,
    *,
    is_anonymous: bool,
) -> Any:
    session = Session(None, data=None, new=True)
    session["authenticated"] = True
    session["token"] = {"type": "keypair", "access_key": "AKTEST", "secret_key": "SKTEST"}

    @web.middleware
    async def session_middleware(request: web.Request, handler: Handler) -> web.StreamResponse:
        request[SESSION_KEY] = session
        return await handler(request)

    app = web.Application(middlewares=[session_middleware])
    app["config"] = MagicMock(
        api=MagicMock(domain="default", ssl_verify=False),
        service=MagicMock(enable_signup=True),
    )
    app["client_pool"] = client_pool
    app.router.add_route(
        "*",
        "/func/{path:.*$}",
        partial(web_handler, endpoint_pool=endpoint_pool, is_anonymous=is_anonymous),
    )
    app.router.add_route(
        "*",
        "/pipeline/{path:.*$}",
        partial(web_plugin_handler, endpoint_pool=endpoint_pool, is_anonymous=is_anonymous),
    )
    return await aiohttp_client(app, cookie_jar=aiohttp.DummyCookieJar())


@pytest.mark.parametrize("prefix", ["/func", "/pipeline"])
@pytest.mark.parametrize("is_anonymous", [True, False])
class TestRequestCookieForwarding:
    async def test_each_request_carries_only_its_own_cookie(
        self,
        aiohttp_client: Any,
        server_client_pool: ClientPool,
        cookie_upstream: tuple[str, list[str | None]],
        prefix: str,
        is_anonymous: bool,
    ) -> None:
        endpoint, received = cookie_upstream
        async with _endpoint_pool([endpoint]) as endpoint_pool:
            client = await _cookie_proxy_client(
                aiohttp_client, server_client_pool, endpoint_pool, is_anonymous=is_anonymous
            )
            sent = ["a=1", "b=2; c=3", "d=4"]
            for cookie in sent:
                resp = await client.get(f"{prefix}/test", headers={"Cookie": cookie})
                assert resp.status == 200

        assert received == sent

    async def test_cookieless_request_carries_no_cookie_after_cookie_requests(
        self,
        aiohttp_client: Any,
        server_client_pool: ClientPool,
        cookie_upstream: tuple[str, list[str | None]],
        prefix: str,
        is_anonymous: bool,
    ) -> None:
        endpoint, received = cookie_upstream
        async with _endpoint_pool([endpoint]) as endpoint_pool:
            client = await _cookie_proxy_client(
                aiohttp_client, server_client_pool, endpoint_pool, is_anonymous=is_anonymous
            )
            for idx in range(3):
                await client.get(f"{prefix}/test", headers={"Cookie": f"user{idx}=secret{idx}"})
            resp = await client.get(f"{prefix}/test")

        assert resp.status == 200
        assert received[-1] is None


class TestDotSegmentPath:
    @pytest.mark.parametrize(
        "url",
        [
            "/func/cloud/..%2Fauth%2Fauthorize",
            "/func/v2/x/public/%2E%2E%2F%2E%2E%2F%2E%2E%2Fadmin%2Fgql",
            "/func/cloud/.%2Fauth",
            "/pipeline/cloud/..%2Fauth%2Fauthorize",
        ],
    )
    async def test_dot_segment_is_rejected_before_upstream(
        self,
        aiohttp_client: Any,
        server_client_pool: ClientPool,
        cookie_upstream: tuple[str, list[str | None]],
        url: str,
    ) -> None:
        endpoint, received = cookie_upstream
        async with _endpoint_pool([endpoint]) as endpoint_pool:
            client = await _cookie_proxy_client(
                aiohttp_client, server_client_pool, endpoint_pool, is_anonymous=True
            )
            resp = await client.get(yarl.URL(url, encoded=True))

        assert resp.status == 400
        assert received == []

    @pytest.mark.parametrize(
        "url", ["/func/cloud/signup", "/func/v2/x/public/y", "/pipeline/folders/a..b"]
    )
    async def test_path_without_dot_segment_is_proxied(
        self,
        aiohttp_client: Any,
        server_client_pool: ClientPool,
        cookie_upstream: tuple[str, list[str | None]],
        url: str,
    ) -> None:
        endpoint, received = cookie_upstream
        async with _endpoint_pool([endpoint]) as endpoint_pool:
            client = await _cookie_proxy_client(
                aiohttp_client, server_client_pool, endpoint_pool, is_anonymous=True
            )
            resp = await client.get(url)

        assert resp.status == 200
        assert len(received) == 1
