import asyncio
import socket
import struct
from collections.abc import AsyncIterator, Sequence
from contextlib import asynccontextmanager
from dataclasses import dataclass, field
from functools import partial
from typing import Any
from unittest.mock import AsyncMock, MagicMock

import aiohttp
import pytest
import yarl
from aiohttp import web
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
async def _endpoint_pool(endpoints: list[str]) -> AsyncIterator[HealthyEndpointPool]:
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


def _proxy_app(
    client_pool: ClientPool,
    endpoint_pool: HealthyEndpointPool,
    middlewares: Sequence[Middleware] = (),
) -> web.Application:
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
    return app


async def _proxy_client(
    aiohttp_client: Any,
    client_pool: ClientPool,
    endpoint_pool: HealthyEndpointPool,
    middlewares: Sequence[Middleware] = (),
) -> Any:
    return await aiohttp_client(_proxy_app(client_pool, endpoint_pool, middlewares))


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


_REQUEST_WITH_PARTIAL_BODY = (
    b"POST /func/admin/gql HTTP/1.1\r\n"
    b"Host: webserver\r\n"
    b"Content-Type: application/json\r\n"
    b"Content-Length: 100\r\n"
    b"\r\n"
    b'{"query": "{'
)


@dataclass
class _UpstreamAwaitingRequestBody:
    url: str
    request_heads: asyncio.Queue[None]


@pytest.fixture
async def upstream_awaiting_request_body() -> AsyncIterator[_UpstreamAwaitingRequestBody]:
    """An upstream that reports each request head and then reads the body until its peer closes."""
    request_heads: asyncio.Queue[None] = asyncio.Queue()

    async def handle(reader: asyncio.StreamReader, writer: asyncio.StreamWriter) -> None:
        await reader.readuntil(b"\r\n\r\n")
        request_heads.put_nowait(None)
        await reader.read()
        writer.close()

    server = await asyncio.start_server(handle, "127.0.0.1", 0)
    try:
        yield _UpstreamAwaitingRequestBody(
            url=f"http://127.0.0.1:{server.sockets[0].getsockname()[1]}/",
            request_heads=request_heads,
        )
    finally:
        server.close()
        await server.wait_closed()


@dataclass
class _ProxyToUpstreamAwaitingRequestBody:
    proxy_port: int
    upstream: _UpstreamAwaitingRequestBody
    endpoint_pool: HealthyEndpointPool
    answered_statuses: asyncio.Queue[int]


@pytest.fixture
async def proxy_to_upstream_awaiting_request_body(
    client_pool: ClientPool,
    upstream_awaiting_request_body: _UpstreamAwaitingRequestBody,
) -> AsyncIterator[_ProxyToUpstreamAwaitingRequestBody]:
    answered_statuses: asyncio.Queue[int] = asyncio.Queue()

    @web.middleware
    async def record_answered_status(request: web.Request, handler: Handler) -> web.StreamResponse:
        try:
            resp = await handler(request)
        except web.HTTPException as e:
            answered_statuses.put_nowait(e.status)
            raise
        answered_statuses.put_nowait(resp.status)
        return resp

    async with _endpoint_pool([upstream_awaiting_request_body.url]) as endpoint_pool:
        # Run it like the webserver does: the aiohttp test server cancels the handler when the
        # client disconnects, and the webserver's AppRunner does not.
        runner = web.AppRunner(
            _proxy_app(client_pool, endpoint_pool, middlewares=[record_answered_status])
        )
        await runner.setup()
        await web.TCPSite(runner, "127.0.0.1", 0).start()
        try:
            yield _ProxyToUpstreamAwaitingRequestBody(
                proxy_port=runner.addresses[0][1],
                upstream=upstream_awaiting_request_body,
                endpoint_pool=endpoint_pool,
                answered_statuses=answered_statuses,
            )
        finally:
            await runner.cleanup()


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

    async def test_disconnect_while_request_body_is_forwarded_is_not_counted_against_upstream(
        self,
        proxy_to_upstream_awaiting_request_body: _ProxyToUpstreamAwaitingRequestBody,
    ) -> None:
        proxy = proxy_to_upstream_awaiting_request_body
        answered_statuses: list[int] = []

        # The failure threshold is 3, so 3 disconnects would mark the endpoint unhealthy.
        for _ in range(3):
            _, writer = await asyncio.open_connection("127.0.0.1", proxy.proxy_port)
            writer.write(_REQUEST_WITH_PARTIAL_BODY)
            await asyncio.wait_for(proxy.upstream.request_heads.get(), timeout=5)
            # Linger 0 closes with a reset while the proxy still waits for the rest of the body.
            writer.get_extra_info("socket").setsockopt(
                socket.SOL_SOCKET, socket.SO_LINGER, struct.pack("ii", 1, 0)
            )
            writer.transport.abort()
            answered_statuses.append(
                await asyncio.wait_for(proxy.answered_statuses.get(), timeout=5)
            )

        assert answered_statuses == [499, 499, 499]
        assert proxy.endpoint_pool.is_healthy(proxy.upstream.url)


@dataclass
class _SessionStore:
    session: Session
    saved: asyncio.Event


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
    storage = MagicMock()
    storage.save_session = AsyncMock(side_effect=lambda *_args: store.saved.set())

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


class TestStickyWebsocket:
    async def test_refused_saved_endpoint_reconnects_to_another_and_saves_it(
        self,
        aiohttp_client: Any,
        client_pool: ClientPool,
        refused_endpoint: str,
        ws_upstream: _Upstream,
    ) -> None:
        session = Session(None, data=None, new=True)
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
            assert session["api_endpoints"]["app1"] == ws_upstream.url
            assert not endpoint_pool.is_healthy(refused_endpoint)

    async def test_healthy_saved_endpoint_is_kept(
        self,
        aiohttp_client: Any,
        client_pool: ClientPool,
        refused_endpoint: str,
        ws_upstream: _Upstream,
    ) -> None:
        session = Session(None, data=None, new=True)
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
